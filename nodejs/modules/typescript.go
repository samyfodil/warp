package modules

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

const tsScript = "node:internal/modules/typescript"

func init() { register("internal/modules/typescript", (*mod).typescriptExports) }

// tsMod is internal/modules/typescript: TypeScript stripped of its types, or transformed, by amaro's
// parser. warp is a build without amaro (no process.versions.amaro): where the parser would load,
// internal/util's assertTypeScript throws ERR_NO_TYPESCRIPT, after the validation both share.
type tsMod struct {
	m *mod
	f *frames

	util, assert            js.Value // internal/util's and internal/assert's exports
	stripModuleFn, stripFn  js.Value
	loadParser, parsingMode js.Value // node's getLazy functions
	getEntry, saveEntry     js.Value // the modules binding's compile cache entries
	stripped, transformed   js.Value // cachedCodeTypes' kStrippedTypeScript, kTransformedTypeScript
	transformedMaps         js.Value // and kTransformedTypeScriptWithSourceMaps
	modes, sourceMaps       js.Value // validateOneOf's lists: strip, transform; false, undefined
	hasOwn                  js.Value // ObjectPrototypeHasOwnProperty
}

func (m *mod) typescriptExports() (js.Value, error) {
	r := m.r
	t := &tsMod{m: m, f: newFrames(r, tsScript)}
	var err error
	if t.util, err = builtin.Require(r, "internal/util"); err != nil {
		return js.Value{}, err
	}
	if t.assert, err = builtin.Require(r, "internal/assert"); err != nil {
		return js.Value{}, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	if t.hasOwn, err = prim.Get("ObjectPrototypeHasOwnProperty"); err != nil {
		return js.Value{}, err
	}
	types, err := m.modulesBinding.Get("cachedCodeTypes")
	if err != nil {
		return js.Value{}, err
	}
	for _, g := range []struct {
		dst  *js.Value
		o    js.Value
		name string
	}{
		{&t.getEntry, m.modulesBinding, "getCompileCacheEntry"},
		{&t.saveEntry, m.modulesBinding, "saveCompileCacheEntry"},
		{&t.stripped, types, "kStrippedTypeScript"},
		{&t.transformed, types, "kTransformedTypeScript"},
		{&t.transformedMaps, types, "kTransformedTypeScriptWithSourceMaps"},
	} {
		if *g.dst, err = g.o.Get(g.name); err != nil {
			return js.Value{}, err
		}
	}
	if t.modes, err = r.NewArray(t.str("strip"), t.str("transform")); err != nil {
		return js.Value{}, err
	}
	if t.sourceMaps, err = r.NewArray(r.Bool(false), js.Value{}); err != nil {
		return js.Value{}, err
	}
	getLazy, err := t.util.Get("getLazy")
	if err != nil {
		return js.Value{}, err
	}
	for _, l := range []struct {
		dst *js.Value
		fn  js.Func
	}{{&t.parsingMode, t.parsingModeInit}, {&t.loadParser, t.loadParserInit}} {
		init, err := r.NewScopedMethod("", 0, l.fn)
		if err != nil {
			return js.Value{}, err
		}
		if *l.dst, err = r.Call(getLazy, t.util, init); err != nil {
			return js.Value{}, err
		}
	}
	exports, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, e := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&t.stripModuleFn, "stripTypeScriptModuleTypes", 2, t.stripModuleTypes},
		{&t.stripFn, "stripTypeScriptTypes", 1, t.stripTypes},
	} {
		if *e.dst, err = goutil.Function(r, e.name, e.length, e.fn); err != nil {
			return js.Value{}, err
		}
		if err := exports.Set(e.name, *e.dst); err != nil {
			return js.Value{}, err
		}
	}
	return exports, nil
}

func (t *tsMod) str(s string) js.Value {
	v, _ := t.m.r.ToValue(s)
	return v
}

// call is o[name](args...).
func (t *tsMod) call(o js.Value, name string, args ...js.Value) (js.Value, error) {
	fn, err := o.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return t.m.r.Call(fn, o, args...)
}

// utilFn calls internal/util's function name, destructured as node's module destructures it.
func (t *tsMod) utilFn(name string, args ...js.Value) (js.Value, error) {
	fn, err := t.util.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return t.m.r.Call(fn, js.Value{}, args...)
}

// parsingModeInit is getTypeScriptParsingMode's initializer: transform with
// --experimental-transform-types, else strip-only.
func (t *tsMod) parsingModeInit(js.FunctionCall) (js.Value, error) {
	if on, _ := builtin.OptionValue("--experimental-transform-types").(bool); on {
		return t.str("transform"), nil
	}
	return t.str("strip-only"), nil
}

// loadParserInit is loadTypeScriptParser's initializer: assertTypeScript(), then amaro's
// transformSync.
func (t *tsMod) loadParserInit(js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := t.f.in("", 45, 3, func() error {
		if _, err := t.utilFn("assertTypeScript"); err != nil {
			return err
		}
		t.f.at("", 46, 17)
		amaro, err := builtin.Require(t.m.r, "internal/deps/amaro/dist/index")
		if err != nil {
			return err
		}
		t.f.at("", 47, 16)
		out, err = amaro.Get("transformSync")
		return err
	})
	return out, err
}

// parse is node's parseTypeScript(source, options), in its frame: the parser's { code, map }, or its
// failure as node's error.
func (t *tsMod) parse(source, options js.Value) (js.Value, error) {
	r := t.m.r
	const fn = "parseTypeScript"
	var out js.Value
	err := t.f.in(fn, 57, 17, func() error {
		parse, err := r.Call(t.loadParser, js.Value{})
		if err != nil {
			return err
		}
		t.f.at(fn, 59, 12)
		res, err := r.Call(parse, js.Value{}, source, options)
		if err == nil {
			out = res
			return nil
		}
		thrownErr, ok := thrown(err)
		if !ok {
			return err
		}
		var code js.Value
		if !thrownErr.IsNullish() {
			if code, err = thrownErr.Get("code"); err != nil {
				return err
			}
		}
		switch {
		case code.IsString() && code.String() == "UnsupportedSyntax":
			return t.syntaxError(thrownErr, 67, "ERR_UNSUPPORTED_TYPESCRIPT_SYNTAX")
		case code.IsString() && code.String() == "InvalidSyntax":
			return t.syntaxError(thrownErr, 69, "ERR_INVALID_TYPESCRIPT_SYNTAX")
		case thrownErr.IsString():
			t.f.at(fn, 72, 49)
			_, err := t.call(t.assert, "fail", thrownErr)
			return err
		}
		ok = !thrownErr.IsNullish()
		if ok {
			t.f.at(fn, 73, 33)
			has, err := r.Call(t.hasOwn, js.Value{}, thrownErr, t.str("message"))
			if err != nil {
				return err
			}
			ok = has.ToBoolean()
		}
		t.f.at(fn, 73, 9)
		if _, err := r.Call(t.assert, js.Value{}, r.Bool(ok)); err != nil {
			return err
		}
		msg, err := thrownErr.Get("message")
		if err != nil {
			return err
		}
		t.f.at(fn, 74, 16)
		_, err = t.call(t.assert, "fail", msg)
		return err
	})
	return out, err
}

// syntaxError throws node's code for the parser's error e, at line:15.
func (t *tsMod) syntaxError(e js.Value, line int, code string) error {
	msg, err := e.Get("message")
	if err != nil {
		return err
	}
	t.f.at("parseTypeScript", line, 15)
	return nerrors.ThrowNew(t.m.r, "", code, msg)
}

// process is node's processTypeScriptCode(code, options), in its frame: the parsed code, with its
// source map inline, or else its sourceURL when options has a filename.
func (t *tsMod) process(code, options js.Value) (js.Value, error) {
	r := t.m.r
	const fn = "processTypeScriptCode"
	var out js.Value
	err := t.f.in(fn, 129, 42, func() error {
		res, err := t.parse(code, options)
		if err != nil {
			return err
		}
		t.f.at(fn, 129, 11)
		transformed, err := goutil.Destructure(r, res, "code", "parseTypeScript(...)")
		if err != nil {
			return err
		}
		t.f.at(fn, 129, 34)
		sourceMap, err := res.Get("map")
		if err != nil {
			return err
		}
		if sourceMap.ToBoolean() {
			t.f.at(fn, 132, 12)
			out, err = t.addSourceMap(transformed, sourceMap)
			return err
		}
		filename, err := options.Get("filename")
		if err != nil {
			return err
		}
		if !filename.ToBoolean() {
			out = transformed
			return nil
		}
		out, err = t.template(transformed, "\n\n//# sourceURL=", filename)
		return err
	})
	return out, err
}

// template is the template literal `${a}<mid>${b}`.
func (t *tsMod) template(a js.Value, mid string, b js.Value) (js.Value, error) {
	as, err := a.ToString()
	if err != nil {
		return js.Value{}, err
	}
	bs, err := b.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return t.m.r.ToValue(as + mid + bs)
}

// addSourceMap is node's addSourceMap(code, sourceMap), in its frame: code with the source map as a
// base64 data URL.
func (t *tsMod) addSourceMap(code, sourceMap js.Value) (js.Value, error) {
	r := t.m.r
	const fn = "addSourceMap"
	var out js.Value
	err := t.f.in(fn, 218, 34, func() error {
		buffer, err := builtin.Require(r, "buffer")
		if err != nil {
			return err
		}
		ctor, err := buffer.Get("Buffer")
		if err != nil {
			return err
		}
		buf, err := t.call(ctor, "from", sourceMap)
		if err != nil {
			return err
		}
		t.f.at(fn, 218, 50)
		b64, err := t.call(buf, "toString", t.str("base64"))
		if err != nil {
			return err
		}
		out, err = t.template(code, "\n\n//# sourceMappingURL=data:application/json;base64,", b64)
		return err
	})
	return out, err
}

// options is { mode, sourceMap, filename }, what the parser takes.
func (t *tsMod) options(mode, sourceMap, filename js.Value) (js.Value, error) {
	o, err := t.m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"mode", mode}, {"sourceMap", sourceMap}, {"filename", filename}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// stripTypes is node's stripTypeScriptTypes(code, options = kEmptyObject).
func (t *tsMod) stripTypes(c js.FunctionCall) (js.Value, error) {
	r := t.m.r
	const fn = "stripTypeScriptTypes"
	var out js.Value
	err := t.f.method(fn, 86, 3, c.This, t.stripFn, func() error {
		code, options := c.Argument(0), c.Argument(1)
		if options.IsUndefined() {
			options = t.m.emptyObject
		}
		if _, err := t.utilFn("emitExperimentalWarning", t.str(fn)); err != nil {
			return err
		}
		t.f.at(fn, 87, 3)
		if _, err := util.Validate(r, util.ValidateString, code, t.str("code")); err != nil {
			return err
		}
		t.f.at(fn, 88, 3)
		if _, err := util.Validate(r, util.ValidateObject, options, t.str("options")); err != nil {
			return err
		}
		// const { sourceMap = false, sourceUrl = '' } = options; let { mode = 'strip' } = options;
		var sourceMap, sourceURL, mode js.Value
		for _, d := range []struct {
			dst       *js.Value
			key       string
			line, col int
			def       js.Value
		}{
			{&sourceMap, "sourceMap", 91, 5, r.Bool(false)},
			{&sourceURL, "sourceUrl", 92, 5, t.str("")},
			{&mode, "mode", 94, 9, t.str("strip")},
		} {
			t.f.at(fn, d.line, d.col)
			v, err := options.Get(d.key)
			if err != nil {
				return err
			}
			if v.IsUndefined() {
				v = d.def
			}
			*d.dst = v
		}
		for _, v := range []struct {
			line int
			fn   util.Validator
			args []js.Value
		}{
			{95, util.ValidateOneOf, []js.Value{mode, t.str("options.mode"), t.modes}},
			{96, util.ValidateBoolean, []js.Value{sourceMap, t.str("options.sourceMap")}},
			{97, util.ValidateString, []js.Value{sourceURL, t.str("options.sourceUrl")}},
		} {
			t.f.at(fn, v.line, 3)
			if _, err := util.Validate(r, v.fn, v.args...); err != nil {
				return err
			}
		}
		if mode.IsString() && mode.String() == "strip" {
			t.f.at(fn, 99, 5)
			if _, err := util.Validate(r, util.ValidateOneOf, sourceMap, t.str("options.sourceMap"), t.sourceMaps); err != nil {
				return err
			}
			mode = t.str("strip-only")
		}
		options, err := t.options(mode, sourceMap, sourceURL)
		if err != nil {
			return err
		}
		t.f.at(fn, 106, 10)
		out, err = t.process(code, options)
		return err
	})
	return out, err
}

// stripModuleTypes is node's stripTypeScriptModuleTypes(source, filename, emitWarning = true): a
// module's TypeScript source as JavaScript, from the compile cache when it has it.
func (t *tsMod) stripModuleTypes(c js.FunctionCall) (js.Value, error) {
	r := t.m.r
	const fn = "stripTypeScriptModuleTypes"
	var out js.Value
	err := t.f.method(fn, 166, 5, c.This, t.stripModuleFn, func() error {
		source, filename, emitWarning := c.Argument(0), c.Argument(1), c.Argument(2)
		if emitWarning.IsUndefined() || emitWarning.ToBoolean() {
			if _, err := t.utilFn("emitExperimentalWarning", t.str("Type Stripping")); err != nil {
				return err
			}
		}
		t.f.at(fn, 168, 3)
		if _, err := r.Call(t.assert, js.Value{}, r.Bool(source.IsString())); err != nil {
			return err
		}
		t.f.at(fn, 169, 7)
		under, err := t.utilFn("isUnderNodeModules", filename)
		if err != nil {
			return err
		}
		if under.ToBoolean() {
			t.f.at(fn, 170, 11)
			return nerrors.ThrowNew(r, "", "ERR_UNSUPPORTED_NODE_MODULES_TYPE_STRIPPING", filename)
		}
		sourceMaps, _ := builtin.OptionValue("--enable-source-maps").(bool)
		t.f.at(fn, 174, 16)
		mode, err := r.Call(t.parsingMode, js.Value{})
		if err != nil {
			return err
		}
		typ := t.stripped
		if mode.IsString() && mode.String() == "transform" {
			typ = t.transformed
			if sourceMaps {
				typ = t.transformedMaps
			}
		}
		var cached js.Value
		if filename.ToBoolean() {
			t.f.at(fn, 185, 30)
			if cached, err = r.Call(t.getEntry, js.Value{}, source, filename, typ); err != nil {
				return err
			}
		}
		if !cached.IsNullish() {
			transpiled, err := cached.Get("transpiled")
			if err != nil {
				return err
			}
			if transpiled.ToBoolean() {
				out = transpiled
				return nil
			}
		}
		options, err := t.options(mode, r.Bool(sourceMaps), filename)
		if err != nil {
			return err
		}
		t.f.at(fn, 196, 22)
		transpiled, err := t.process(source, options)
		if err != nil {
			return err
		}
		if cached.ToBoolean() {
			external, err := cached.Get("external")
			if err != nil {
				return err
			}
			t.f.at(fn, 203, 5)
			if _, err := r.Call(t.saveEntry, js.Value{}, external, transpiled); err != nil {
				return err
			}
		}
		out = transpiled
		return nil
	})
	return out, err
}
