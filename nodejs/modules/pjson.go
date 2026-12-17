package modules

import (
	"errors"
	"strings"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

const pjsonScript = "node:internal/modules/package_json_reader"

func init() { register("internal/modules/package_json_reader", (*mod).pjsonExports) }

// pjsonMod is internal/modules/package_json_reader: package.json files as the modules binding
// reads them, made into node's package configs.
type pjsonMod struct {
	m *mod
	f *frames

	readFn, readPackageFn, nearestFn, scopeConfigFn, packageTypeFn, jsonURLFn, findFn js.Value

	readPackageJSON, nearestParent, scopeConfig, internalModuleStat js.Value
	defaultResolve                                                  js.Value
}

func (m *mod) pjsonOf() (*pjsonMod, error) {
	if m.pjson != nil {
		return m.pjson, nil
	}
	p := &pjsonMod{m: m, f: newFrames(m.r, pjsonScript)}
	for _, b := range []struct {
		dst  *js.Value
		o    js.Value
		name string
	}{
		{&p.readPackageJSON, m.modulesBinding, "readPackageJSON"},
		{&p.nearestParent, m.modulesBinding, "getNearestParentPackageJSON"},
		{&p.scopeConfig, m.modulesBinding, "getPackageScopeConfig"},
		{&p.internalModuleStat, m.fsBinding, "internalModuleStat"},
	} {
		v, err := b.o.Get(b.name)
		if err != nil {
			return nil, err
		}
		*b.dst = v
	}
	m.pjson = p
	return p, nil
}

func (m *mod) pjsonExports() (js.Value, error) {
	p, err := m.pjsonOf()
	if err != nil {
		return js.Value{}, err
	}
	r := m.r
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
		{&p.readFn, "read", 1, p.readCall},
		{&p.readPackageFn, "readPackage", 1, p.readPackageCall},
		{&p.nearestFn, "getNearestParentPackageJSON", 1, p.nearestCall},
		{&p.scopeConfigFn, "getPackageScopeConfig", 1, p.scopeConfigCall},
		{&p.packageTypeFn, "getPackageType", 1, p.packageTypeCall},
		{&p.jsonURLFn, "getPackageJSONURL", 2, p.jsonURLCall},
		{&p.findFn, "findPackageJSON", 1, p.findCall},
	} {
		fn, err := goutil.Function(r, e.name, e.length, e.fn)
		if err != nil {
			return js.Value{}, err
		}
		*e.dst = fn
		if err := exports.Set(e.name, fn); err != nil {
			return js.Value{}, err
		}
	}
	return exports, nil
}

// pkgConfig is a package config as the modules binding serializes it.
type pkgConfig struct {
	exists                 bool
	path                   js.Value
	name, main, typ        js.Value
	imports, exports       js.Value
	hasImports, hasExports bool
}

// deserialize is node's deserializePackageJSON(path, contents): contents is the binding's array,
// or undefined for no package.json. An imports or exports field holding JSON is parsed now: node
// spreads the getters that parse it lazily, which runs them.
func (p *pjsonMod) deserialize(path, contents js.Value) (pkgConfig, error) {
	if contents.IsUndefined() {
		typ, err := p.m.r.ToValue("none")
		return pkgConfig{path: path, typ: typ}, err
	}
	var at [6]js.Value
	for i := range at {
		v, err := contents.GetIndex(int64(i))
		if err != nil {
			return pkgConfig{}, err
		}
		at[i] = v
	}
	c := pkgConfig{exists: true, path: path, name: at[0], main: at[1], typ: at[2]}
	if !at[5].IsNullish() {
		c.path = at[5]
	}
	var err error
	if c.hasImports = !at[3].IsNullish(); c.hasImports {
		if c.imports, err = p.parseField(at[3]); err != nil {
			return pkgConfig{}, err
		}
	}
	if c.hasExports = !at[4].IsNullish(); c.hasExports {
		if c.exports, err = p.parseField(at[4]); err != nil {
			return pkgConfig{}, err
		}
	}
	return c, nil
}

// parseField is an imports or exports field: a string, or the JSON of an array or object.
func (p *pjsonMod) parseField(v js.Value) (js.Value, error) {
	if s := v.String(); v.IsString() && (strings.HasPrefix(s, "[") || strings.HasPrefix(s, "{")) {
		return p.m.r.Call(p.m.jsonParse, js.Value{}, v)
	}
	return v, nil
}

// data is the config's { __proto__: null, name, main, type, imports, exports } with the fields
// it has, followed by extra.
func (p *pjsonMod) data(c pkgConfig, extra ...any) (js.Value, error) {
	o, err := p.m.r.NewObjectWithPrototype(p.m.null)
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		name string
		v    js.Value
		has  bool
	}{
		{"name", c.name, !c.name.IsNullish()}, {"main", c.main, !c.main.IsNullish()},
		{"type", c.typ, !c.typ.IsNullish()}, {"imports", c.imports, c.hasImports},
		{"exports", c.exports, c.hasExports},
	} {
		if f.has {
			if err := o.Set(f.name, f.v); err != nil {
				return js.Value{}, err
			}
		}
	}
	for i := 0; i+1 < len(extra); i += 2 {
		if err := o.Set(extra[i].(string), extra[i+1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// deserialized is node's DeserializedPackageConfig { data, exists, path }.
func (p *pjsonMod) deserialized(c pkgConfig) (js.Value, error) {
	data, err := p.data(c)
	if err != nil {
		return js.Value{}, err
	}
	o, err := p.m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v any
	}{{"data", data}, {"exists", c.exists}, {"path", c.path}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// config is a PackageConfig: { __proto__: null, ...data, exists, pjsonPath }.
func (p *pjsonMod) config(c pkgConfig) (js.Value, error) {
	return p.data(c, "exists", c.exists, "pjsonPath", c.path)
}

// str is `${v}` at line:col of name's frame.
func (p *pjsonMod) str(name string, line, col int, v js.Value) (js.Value, error) {
	if v.IsString() {
		return v, nil
	}
	p.f.At(name, line, col)
	s, err := v.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return p.m.r.ToValue(s)
}

func (p *pjsonMod) readCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := p.f.Method("read", 110, 33, c.This, p.readFn, func() (err error) {
		out, err = p.read(c.Argument(0), c.Argument(1))
		return err
	})
	return out, err
}

// read is node's read(jsonPath, { base, specifier, isESM } = kEmptyObject), in its frame.
func (p *pjsonMod) read(jsonPath, options js.Value) (js.Value, error) {
	r := p.m.r
	if options.IsUndefined() {
		options = p.m.emptyObject
	}
	var base, specifier, isESM js.Value
	// The parameter pattern { base, specifier, isESM } = kEmptyObject reads each key at its name.
	for _, d := range []struct {
		dst *js.Value
		key string
		col int
	}{{&base, "base", 27}, {&specifier, "specifier", 33}, {&isESM, "isESM", 44}} {
		p.f.At("read", 107, d.col)
		v, err := goutil.Destructure(r, options, d.key, "(intermediate value)(intermediate value)(intermediate value)")
		if err != nil {
			return js.Value{}, err
		}
		*d.dst = v
	}
	var err error
	if !base.IsNullish() {
		if base, err = p.str("read", 113, 35, base); err != nil {
			return js.Value{}, err
		}
	} else {
		base = js.Value{}
	}
	if !specifier.IsNullish() {
		if specifier, err = p.str("read", 114, 40, specifier); err != nil {
			return js.Value{}, err
		}
	} else {
		specifier = js.Value{}
	}
	p.f.At("read", 110, 33)
	parsed, err := r.Call(p.readPackageJSON, p.m.modulesBinding, jsonPath, isESM, base, specifier)
	if err != nil {
		return js.Value{}, err
	}
	c, err := p.deserialize(jsonPath, parsed)
	if err != nil {
		return js.Value{}, err
	}
	return p.config(c)
}

func (p *pjsonMod) readPackageCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := p.f.Method("readPackage", 135, 20, c.This, p.readPackageFn, func() (err error) {
		out, err = p.readPackage(c.Argument(0))
		return err
	})
	return out, err
}

// readPackage is node's readPackage(requestPath), in its frame: read(path.resolve(requestPath,
// 'package.json')).
func (p *pjsonMod) readPackage(requestPath js.Value) (js.Value, error) {
	s, err := p.m.path.ResolveValue(p.m.path.Module(), requestPath, "package.json")
	if err != nil {
		return js.Value{}, err
	}
	resolved, err := p.m.r.ToValue(s)
	if err != nil {
		return js.Value{}, err
	}
	p.f.At("readPackage", 135, 10)
	var out js.Value
	err = p.f.In("read", 110, 33, func() (err error) {
		out, err = p.read(resolved, js.Value{})
		return err
	})
	return out, err
}

func (p *pjsonMod) nearestCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := p.f.Method("getNearestParentPackageJSON", 145, 33, c.This, p.nearestFn, func() (err error) {
		out, err = p.nearest(c.Argument(0))
		return err
	})
	return out, err
}

// nearest is node's getNearestParentPackageJSON(checkPath), in its frame.
func (p *pjsonMod) nearest(checkPath js.Value) (js.Value, error) {
	res, err := p.m.r.Call(p.nearestParent, p.m.modulesBinding, checkPath)
	if err != nil || res.IsUndefined() {
		return js.Value{}, err
	}
	c, err := p.deserialize(checkPath, res)
	if err != nil {
		return js.Value{}, err
	}
	return p.deserialized(c)
}

func (p *pjsonMod) scopeConfigCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := p.f.Method("getPackageScopeConfig", 160, 55, c.This, p.scopeConfigFn, func() (err error) {
		out, err = p.scopeConfigOf(c.Argument(0))
		return err
	})
	return out, err
}

// scopeConfigOf is node's getPackageScopeConfig(resolved), in its frame.
func (p *pjsonMod) scopeConfigOf(resolved js.Value) (js.Value, error) {
	r := p.m.r
	s, err := p.str("getPackageScopeConfig", 160, 58, resolved)
	if err != nil {
		return js.Value{}, err
	}
	p.f.At("getPackageScopeConfig", 160, 33)
	res, err := r.Call(p.scopeConfig, p.m.modulesBinding, s)
	if err != nil {
		return js.Value{}, err
	}
	if res.IsArray() {
		c, err := p.deserialize(s, res)
		if err != nil {
			return js.Value{}, err
		}
		return p.config(c)
	}
	o, err := r.NewObjectWithPrototype(p.m.null)
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v any
	}{{"pjsonPath", res}, {"exists", false}, {"type", "none"}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// scopeConfigIn is a plain call of getPackageScopeConfig(resolved), in its frame.
func (p *pjsonMod) scopeConfigIn(resolved js.Value) (out js.Value, err error) {
	err = p.f.In("getPackageScopeConfig", 160, 55, func() (err error) {
		out, err = p.scopeConfigOf(resolved)
		return err
	})
	return out, err
}

func (p *pjsonMod) packageTypeCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := p.f.Method("getPackageType", 189, 10, c.This, p.packageTypeFn, func() (err error) {
		out, err = p.packageTypeOf(c.Argument(0))
		return err
	})
	return out, err
}

// packageTypeIn is a plain call of getPackageType(url), in its frame.
func (p *pjsonMod) packageTypeIn(url js.Value) (out js.Value, err error) {
	err = p.f.In("getPackageType", 189, 10, func() (err error) {
		out, err = p.packageTypeOf(url)
		return err
	})
	return out, err
}

// packageTypeOf is node's getPackageType(url): getPackageScopeConfig(url).type.
func (p *pjsonMod) packageTypeOf(url js.Value) (js.Value, error) {
	config, err := p.scopeConfigIn(url)
	if err != nil {
		return js.Value{}, err
	}
	return config.Get("type")
}

// parsePackageName is node's parsePackageName(specifier, base), in its frame: the package's name
// and subpath, and whether it is scoped.
func (p *pjsonMod) parsePackageName(specifier, base js.Value) (name, subpath string, scoped bool, err error) {
	s := specifier.String()
	sep := strings.IndexByte(s, '/')
	valid := true
	if strings.HasPrefix(s, "@") {
		scoped = true
		if sep == -1 {
			valid = false
		} else if i := strings.IndexByte(s[sep+1:], '/'); i >= 0 {
			sep += 1 + i
		} else {
			sep = -1
		}
	}
	name = s
	if sep != -1 {
		name = s[:sep]
	}
	if strings.HasPrefix(name, ".") || strings.ContainsAny(name, "%\\") {
		valid = false
	}
	if !valid {
		p.f.At("parsePackageName", 223, 49)
		path, err := p.urlCall("fileURLToPath", base)
		if err != nil {
			return "", "", false, err
		}
		p.f.At("parsePackageName", 222, 11)
		return "", "", false, nerrors.ThrowNew(p.m.r, "TypeError", "ERR_INVALID_MODULE_SPECIFIER", specifier, "is not a valid package name", path)
	}
	subpath = "."
	if sep != -1 {
		subpath += s[sep:]
	}
	return name, subpath, scoped, nil
}

// urlCall is internal/url's name(args...).
func (p *pjsonMod) urlCall(name string, args ...js.Value) (js.Value, error) {
	fn, err := p.m.url.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return p.m.r.Call(fn, js.Value{}, args...)
}

// newURL is new URL(input, base).
func (p *pjsonMod) newURL(input string, base js.Value) (js.Value, error) {
	ctor, err := p.m.url.Get("URL")
	if err != nil {
		return js.Value{}, err
	}
	in, err := p.m.r.ToValue(input)
	if err != nil {
		return js.Value{}, err
	}
	return p.m.r.Construct(ctor, ctor, in, base)
}

func (p *pjsonMod) jsonURLCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := p.f.Method("getPackageJSONURL", 233, 53, c.This, p.jsonURLFn, func() (err error) {
		out, err = p.jsonURL(c.Argument(0), c.Argument(1))
		return err
	})
	return out, err
}

// jsonURL is node's getPackageJSONURL(specifier, base), in its frame: { packageJSONUrl,
// packageJSONPath, packageSubpath }.
func (p *pjsonMod) jsonURL(specifier, base js.Value) (js.Value, error) {
	r := p.m.r
	const fn = "getPackageJSONURL"
	var name, subpath string
	var scoped bool
	if err := p.f.In("parsePackageName", 199, 20, func() (err error) {
		name, subpath, scoped, err = p.parsePackageName(specifier, base)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	result := func(url, path js.Value) (js.Value, error) {
		o, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, kv := range []struct {
			k string
			v any
		}{{"packageJSONUrl", url}, {"packageJSONPath", path}, {"packageSubpath", subpath}} {
			if err := o.Set(kv.k, kv.v); err != nil {
				return js.Value{}, err
			}
		}
		return o, nil
	}
	p.f.At(fn, 236, 25)
	var config js.Value
	if err := p.f.In("getPackageScopeConfig", 160, 55, func() (err error) {
		config, err = p.scopeConfigOf(base)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	exists, err := config.Get("exists")
	if err != nil {
		return js.Value{}, err
	}
	if exists.ToBoolean() {
		exp, err := config.Get("exports")
		if err != nil {
			return js.Value{}, err
		}
		if !exp.IsNullish() {
			n, err := config.Get("name")
			if err != nil {
				return js.Value{}, err
			}
			if n.IsString() && n.String() == name {
				path, err := config.Get("pjsonPath")
				if err != nil {
					return js.Value{}, err
				}
				p.f.At(fn, 240, 32)
				url, err := p.urlCall("pathToFileURL", path)
				if err != nil {
					return js.Value{}, err
				}
				return result(url, path)
			}
		}
	}
	p.f.At(fn, 244, 24)
	url, err := p.newURL("./node_modules/"+name+"/package.json", base)
	if err != nil {
		return js.Value{}, err
	}
	p.f.At(fn, 245, 25)
	path, err := p.urlCall("fileURLToPath", url)
	if err != nil {
		return js.Value{}, err
	}
	up := "../../../node_modules/" + name + "/package.json"
	if scoped {
		up = "../" + up
	}
	for {
		s := path.String()
		dir, err := r.ToValue(s[:max(len(s)-len("/package.json"), 0)])
		if err != nil {
			return js.Value{}, err
		}
		p.f.At(fn, 248, 36)
		stat, err := r.Call(p.internalModuleStat, p.m.fsBinding, p.m.fsBinding, dir)
		if err != nil {
			return js.Value{}, err
		}
		if n, _ := stat.ToNumber(); n == 1 {
			return result(url, path)
		}
		last := s
		p.f.At(fn, 255, 24)
		if url, err = p.newURL(up, url); err != nil {
			return js.Value{}, err
		}
		p.f.At(fn, 259, 25)
		if path, err = p.urlCall("fileURLToPath", url); err != nil {
			return js.Value{}, err
		}
		if wtf8.CountUnits(path.String()) == wtf8.CountUnits(last) {
			break
		}
	}
	p.f.At(fn, 267, 47)
	basePath, err := p.urlCall("fileURLToPath", base)
	if err != nil {
		return js.Value{}, err
	}
	p.f.At(fn, 267, 9)
	return js.Value{}, nerrors.ThrowNew(r, "Error", "ERR_MODULE_NOT_FOUND", name, basePath, nil)
}

func (p *pjsonMod) findCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := p.f.Method("findPackageJSON", 278, 11, c.This, p.findFn, func() (err error) {
		out, err = p.find(c.Arguments)
		return err
	})
	return out, err
}

// find is node's findPackageJSON(specifier, base = 'data:'), in its frame.
func (p *pjsonMod) find(args []js.Value) (js.Value, error) {
	r := p.m.r
	const fn = "findPackageJSON"
	if len(args) == 0 {
		return js.Value{}, nerrors.MissingArgs(r, "specifier")
	}
	specifier := args[0]
	base := js.Value{}
	if len(args) > 1 {
		base = args[1]
	}
	var err error
	if base.IsUndefined() {
		if base, err = r.ToValue("data:"); err != nil {
			return js.Value{}, err
		}
	}
	if !specifier.IsString() {
		p.f.At(fn, 281, 5)
		s, err := specifier.ToString()
		if err != nil {
			if _, ok := thrown(err); !ok {
				return js.Value{}, err
			}
			p.f.At(fn, 283, 5)
			if _, err := util.Validate(r, util.ValidateString, specifier, p.str2("specifier")); err != nil {
				return js.Value{}, err
			}
		}
		if specifier, err = r.ToValue(s); err != nil {
			return js.Value{}, err
		}
	}
	parentURL := base
	p.f.At(fn, 287, 8)
	isURL, err := p.urlCall("isURL", base)
	if err != nil {
		return js.Value{}, err
	}
	if !isURL.ToBoolean() {
		p.f.At(fn, 288, 5)
		if _, err := util.Validate(r, util.ValidateString, base, p.str2("base")); err != nil {
			return js.Value{}, err
		}
		if p.m.path.IsAbsolute(base.String()) {
			p.f.At(fn, 289, 41)
			parentURL, err = p.urlCall("pathToFileURL", base)
		} else {
			p.f.At(fn, 289, 63)
			ctor, gerr := p.m.url.Get("URL")
			if gerr != nil {
				return js.Value{}, gerr
			}
			parentURL, err = r.Construct(ctor, ctor, base)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	s := specifier.String()
	if s != "" && !strings.HasPrefix(s, ".") && !strings.HasPrefix(s, "/") {
		p.f.At(fn, 292, 69)
		can, err := r.Call(p.m.urlCanParse, js.Value{}, specifier)
		if err != nil {
			return js.Value{}, err
		}
		if !can.ToBoolean() {
			p.f.At(fn, 294, 33)
			var res js.Value
			if err := p.f.In("getPackageJSONURL", 233, 53, func() (err error) {
				res, err = p.jsonURL(specifier, parentURL)
				return err
			}); err != nil {
				return js.Value{}, err
			}
			return res.Get("packageJSONPath")
		}
	}
	if p.defaultResolve.IsUndefined() || !p.defaultResolve.IsFunction() {
		p.f.At(fn, 299, 22)
		resolve, err := builtin.Require(r, "internal/modules/esm/resolve")
		if err != nil {
			return js.Value{}, err
		}
		p.f.At(fn, 299, 60)
		if p.defaultResolve, err = resolve.Get("defaultResolve"); err != nil {
			return js.Value{}, err
		}
	}
	var target js.Value
	ctx, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	pu, err := p.str(fn, 307, 70, parentURL)
	if err != nil {
		return js.Value{}, err
	}
	if err := ctx.Set("parentURL", pu); err != nil {
		return js.Value{}, err
	}
	p.f.At(fn, 307, 22)
	res, err := r.Call(p.defaultResolve, js.Value{}, specifier, ctx)
	if err == nil {
		p.f.At(fn, 307, 77)
		target, err = goutil.Get(r, res, p.str2("url"))
	}
	if err != nil {
		thrown, ok := thrown(err)
		if !ok {
			return js.Value{}, err
		}
		p.f.At(fn, 309, 13)
		code, gerr := goutil.Get(r, thrown, p.str2("code"))
		if gerr != nil {
			return js.Value{}, gerr
		}
		if !code.IsString() || code.String() != "ERR_UNSUPPORTED_DIR_IMPORT" {
			return js.Value{}, err
		}
		p.f.At(fn, 310, 28)
		if target, err = thrown.Get("url"); err != nil {
			return js.Value{}, err
		}
	}
	p.f.At(fn, 316, 43)
	path, err := p.urlCall("fileURLToPath", target)
	if err != nil {
		return js.Value{}, err
	}
	p.f.At(fn, 316, 15)
	var pkg js.Value
	if err := p.f.In("getNearestParentPackageJSON", 145, 33, func() (err error) {
		pkg, err = p.nearest(path)
		return err
	}); err != nil {
		return js.Value{}, err
	}
	if pkg.IsNullish() {
		return js.Value{}, nil
	}
	p.f.At(fn, 318, 13)
	return pkg.Get("path")
}

// str2 is the JS string s.
func (p *pjsonMod) str2(s string) js.Value {
	v, _ := p.m.r.ToValue(s)
	return v
}

// thrown is the value a JS throw err carries, ok false for an error that is no throw.
func thrown(err error) (js.Value, bool) {
	var ex *js.Exception
	if errors.As(err, &ex) {
		return ex.Value(), true
	}
	return js.Value{}, false
}
