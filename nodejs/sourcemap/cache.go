package sourcemap

import (
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/util"
)

// internal/source_map/source_map_cache: the maps of the sources node's loaders compile and of the
// code eval and the Function constructors make, found by the source's URL; whether source maps are
// on (getSourceMapsSupport, setSourceMapsSupport); and findSourceMap, a cached map's SourceMap.
// Node's lib reads each entry as JS, so an entry is node's null-prototype object; the module cache
// is the Go cacheMap, as node's SourceMapCacheMap, its instances held weakly.

const cacheScript = "node:internal/source_map/source_map_cache"

func init() {
	builtin.RegisterInternal("internal/source_map/source_map_cache", loadCache)
	builtin.RegisterInternal("internal/source_map/source_map_cache_map", loadCacheMap)
	builtin.RegisterInternal("internal/source_map/prepare_stack_trace", loadPrepare)
}

type cacheLib struct {
	r     *js.Runtime
	l     *goutil.Lib
	f     *goutil.Frames
	debug *builtin.Debug

	buffer, setSourceMapsNative, defaultPrepare, setInternalPrepare js.Value
	isUnderNodeModules, kEmptyObject, isAbsolute                    js.Value
	fileURLToPath, pathToFileURL, url, urlParse                     js.Value
	jsonParse, objectFreeze, process, mapDataSym, null              js.Value
	findSourceMap, setSourceMapsSupport, maybeCacheSourceMap        js.Value

	support                         js.Value // sourceMapsSupport
	enabled, nodeModules            bool     // its enabled and nodeModules
	generated                       map[string]js.Value
	modules                         *cacheMap
	sourceMap                       js.Value // the SourceMap class, once findSourceMap needed it
	prepare                         js.Value // prepareStackTraceWithSourceMaps
	supportKeys, entryKeys, objKeys []js.PropKey
}

func cacheOf(r *js.Runtime) *cacheLib {
	type key struct{}
	if c, ok := r.Data(key{}).(*cacheLib); ok {
		return c
	}
	c := &cacheLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, cacheScript), debug: builtin.Debuglog(r, "source_map"),
		generated: map[string]js.Value{}}
	r.SetData(key{}, c)
	return c
}

func loadCache(r *js.Runtime, module js.Value) error {
	c := cacheOf(r)
	null, err := r.ToValue(nil)
	if err != nil {
		return err
	}
	c.null = null
	if err := builtin.Take(r, c.l,
		builtin.Prim(&c.jsonParse, "JSONParse"), builtin.Prim(&c.objectFreeze, "ObjectFreeze"),
		builtin.Imp("buffer", &c.buffer, "Buffer"),
		builtin.Imp("internal/validators", nil),
		builtin.Bind("errors", &c.setSourceMapsNative, "setSourceMapsEnabled"),
		builtin.Imp("internal/errors", &c.defaultPrepare, "defaultPrepareStackTrace"),
		builtin.Imp("internal/errors", &c.setInternalPrepare, "setInternalPrepareStackTrace"),
		builtin.Imp("internal/util", &c.isUnderNodeModules, "isUnderNodeModules"),
		builtin.Imp("internal/util", &c.kEmptyObject, "kEmptyObject"),
		builtin.Imp("path", &c.isAbsolute, "isAbsolute"),
		builtin.Imp("internal/url", &c.fileURLToPath, "fileURLToPath"),
		builtin.Imp("internal/url", &c.pathToFileURL, "pathToFileURL"),
		builtin.Imp("internal/url", &c.url, "URL"), builtin.Imp("internal/url", &c.urlParse, "URLParse"),
		builtin.Imp("process", &c.process),
	); err != nil {
		return err
	}
	sym, err := builtin.PrivateSymbol(r, "source_map_data_private_symbol")
	if err != nil {
		return err
	}
	c.mapDataSym = sym
	for _, k := range []struct {
		dst  *[]js.PropKey
		keys []string
	}{
		{&c.supportKeys, []string{"enabled", "nodeModules", "generatedCode"}},
		{&c.entryKeys, []string{"lineLengths", "data", "sourceMapURL", "sourceURL"}},
		{&c.objKeys, []string{"lineLengths", "data", "url"}},
	} {
		for _, name := range k.keys {
			p, ok := c.l.Prop(name)
			if !ok {
				return r.ThrowTypeError("source map cache: no property key %s", name)
			}
			*k.dst = append(*k.dst, p)
		}
	}
	if c.support, err = c.newSupport(false, false, false); err != nil {
		return err
	}
	var getSupport, toObject, generated js.Value
	if err := c.l.Functions(
		goutil.Declare(&c.findSourceMap, "findSourceMap", 1, c.findSourceMapJS),
		goutil.Declare(&getSupport, "getSourceMapsSupport", 0, func(js.FunctionCall) (js.Value, error) {
			return c.support, nil
		}),
		goutil.Declare(&c.setSourceMapsSupport, "setSourceMapsSupport", 1, c.setSourceMapsSupportJS),
		goutil.Declare(&c.maybeCacheSourceMap, "maybeCacheSourceMap", 6, c.maybeCacheSourceMapJS),
		goutil.Declare(&generated, "maybeCacheGeneratedSourceMap", 1, c.maybeCacheGeneratedSourceMapJS),
		goutil.Declare(&toObject, "sourceMapCacheToObject", 0, c.toObject),
	); err != nil {
		return err
	}
	// node's bootstrap gives the errors binding maybeCacheGeneratedSourceMap, which the code
	// generation callback calls while source maps are on: every way of turning them on loads this.
	if h := builtin.ErrorHooksOf(r); !h.MaybeCacheGeneratedSourceMap.IsFunction() {
		h.MaybeCacheGeneratedSourceMap, h.MaybeCacheGeneratedSourceMapGo = generated, c.maybeCacheGenerated
	}
	exports, err := c.l.Scope("findSourceMap", c.findSourceMap, "getSourceMapsSupport", getSupport,
		"setSourceMapsSupport", c.setSourceMapsSupport, "maybeCacheSourceMap", c.maybeCacheSourceMap,
		"maybeCacheGeneratedSourceMap", generated, "sourceMapCacheToObject", toObject)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// newSupport is ObjectFreeze({ __proto__: null, enabled, nodeModules, generatedCode }).
func (c *cacheLib) newSupport(enabled, nodeModules, generatedCode bool) (js.Value, error) {
	r := c.r
	o, err := r.NewObjectWith(c.null, c.supportKeys, []js.Value{r.Bool(enabled), r.Bool(nodeModules), r.Bool(generatedCode)})
	if err != nil {
		return js.Value{}, err
	}
	if _, err := r.Call(c.objectFreeze, js.Value{}, o); err != nil {
		return js.Value{}, err
	}
	return o.Keep(), nil
}

// in runs body as name, the function called at line:col.
func (c *cacheLib) in(name string, line, col int, body func(x *goutil.Run) js.Value) (js.Value, error) {
	return c.l.In(c.f, name, line, col, js.Value{}, js.Value{}, body)
}

// caught is the debug(err) of a catch: the value err throws, logged, or err when it throws none.
func (c *cacheLib) caught(err error) error {
	v, ok := goutil.Thrown(err)
	if !ok {
		return err
	}
	return c.debug.Log(v)
}

// setSourceMapsSupport(enabled, options = kEmptyObject).
func (c *cacheLib) setSourceMapsSupportJS(call js.FunctionCall) (js.Value, error) {
	r := c.r
	enabled, options := call.Argument(0), call.Argument(1)
	if options.IsUndefined() {
		options = c.kEmptyObject
	}
	validate := func(x *goutil.Run, line int, v util.Validator, args ...js.Value) {
		x.Do(line, 3, func() (js.Value, error) { return util.Validate(r, v, args...) })
	}
	return c.l.In(c.f, "setSourceMapsSupport", 68, 3, call.This, c.setSourceMapsSupport, func(x *goutil.Run) js.Value {
		validate(x, 68, util.ValidateBoolean, enabled, x.Str("enabled"))
		validate(x, 69, util.ValidateObject, options, x.Str("options"))
		nodeModules, generatedCode := x.Get(71, 11, options, "nodeModules"), x.Get(71, 32, options, "generatedCode")
		if nodeModules.IsUndefined() {
			nodeModules = r.Bool(false)
		}
		if generatedCode.IsUndefined() {
			generatedCode = r.Bool(false)
		}
		validate(x, 72, util.ValidateBoolean, nodeModules, x.Str("options.nodeModules"))
		validate(x, 73, util.ValidateBoolean, generatedCode, x.Str("options.generatedCode"))
		x.Call(75, 3, c.setSourceMapsNative, js.Value{}, "setSourceMapsNative", enabled)
		on := enabled.ToBoolean()
		if on {
			p := x.Do(79, 9, func() (js.Value, error) { return builtin.Require(r, "internal/source_map/prepare_stack_trace") })
			if x.Err != nil {
				return js.Value{}
			}
			x.Call(80, 5, c.setInternalPrepare, js.Value{}, "setInternalPrepareStackTrace", x.Get(78, 7, p, "prepareStackTraceWithSourceMaps"))
		} else {
			x.Call(82, 5, c.setInternalPrepare, js.Value{}, "setInternalPrepareStackTrace", c.defaultPrepare)
		}
		if x.Err != nil {
			return js.Value{}
		}
		support, err := c.newSupport(on, nodeModules.ToBoolean(), generatedCode.ToBoolean())
		if x.Fail(err); err == nil {
			c.support, c.enabled, c.nodeModules = support, on, nodeModules.ToBoolean()
		}
		return js.Value{}
	})
}

// coverage is process.env.NODE_V8_COVERAGE, read at line:col.
func (c *cacheLib) coverage(x *goutil.Run, line, col int) bool {
	return x.Get(line, col, x.Get(line, col-4, c.process, "env"), "NODE_V8_COVERAGE").ToBoolean()
}

// maybeCacheSourceMap(filename, content, moduleInstance, isGeneratedSource, sourceURL,
// sourceMapURL): content's map, when it has one and source maps are on, cached for filename (as
// normalizeReferrerURL makes it a URL) and sourceURL.
func (c *cacheLib) maybeCacheSourceMapJS(call js.FunctionCall) (js.Value, error) {
	return c.l.In(c.f, "maybeCacheSourceMap", 153, 18, call.This, c.maybeCacheSourceMap, func(x *goutil.Run) js.Value {
		c.cacheSourceMap(x, call.Argument(0), call.Argument(1), call.Argument(2), call.Argument(3).ToBoolean(),
			call.Argument(4), call.Argument(5))
		return js.Value{}
	})
}

func (c *cacheLib) cacheSourceMap(x *goutil.Run, filename, content, moduleInstance js.Value, generated bool, sourceURL, sourceMapURL js.Value) {
	r := c.r
	if !c.coverage(x, 153, 21) && !c.enabled {
		return
	}
	helpers := x.Do(154, 34, func() (js.Value, error) { return builtin.Require(r, "internal/modules/helpers") })
	normalize := x.Get(154, 11, helpers, "normalizeReferrerURL")
	filename = x.Call(155, 14, normalize, js.Value{}, "normalizeReferrerURL", filename)
	if x.Err != nil || filename.IsUndefined() {
		return
	}
	if !c.nodeModules && x.Call(160, 30, c.isUnderNodeModules, js.Value{}, "isUnderNodeModules", filename).ToBoolean() {
		return
	}
	if sourceMapURL.IsUndefined() {
		x.At(166, 20)
		sourceMapURL = c.magicComment(x, content, "sourceMappingURL")
	}
	if x.Err != nil || !sourceMapURL.IsString() {
		return
	}
	if sourceURL.IsUndefined() {
		sourceURL = x.Do(177, 17, func() (js.Value, error) { return c.sourceURLComment(content) })
	}
	data := x.Do(180, 16, func() (js.Value, error) { return c.dataFromURL(filename, sourceMapURL) })
	lengths := x.Do(186, 18, func() (js.Value, error) { return c.lineLengths(content) })
	if x.Err != nil {
		return
	}
	mapURL := sourceMapURL
	if data.ToBoolean() {
		mapURL = c.null
	}
	entry, err := r.NewObjectWith(c.null, c.entryKeys, []js.Value{lengths, data, mapURL, sourceURL})
	if x.Fail(err); err != nil {
		return
	}
	if generated {
		entry = entry.Keep()
		c.generated[filename.String()] = entry
		if sourceURL.ToBoolean() {
			c.generated[sourceURL.String()] = entry
		}
		return
	}
	keys := []string{filename.String()}
	if sourceURL.ToBoolean() {
		keys = append(keys, sourceURL.String())
	}
	x.Do(203, 28, func() (js.Value, error) { return js.Value{}, c.moduleCache().set(keys, entry, moduleInstance) })
}

func (c *cacheLib) moduleCache() *cacheMap {
	if c.modules == nil {
		c.modules = newCacheMap(c.r, c.mapDataSym)
	}
	return c.modules
}

// maybeCacheGeneratedSourceMap(content): the map of eval'd code that names itself with a sourceURL
// comment, cached under that URL; what caching it throws goes to debug.
func (c *cacheLib) maybeCacheGeneratedSourceMapJS(call js.FunctionCall) (js.Value, error) {
	return js.Value{}, c.maybeCacheGenerated(call.Argument(0))
}

func (c *cacheLib) maybeCacheGenerated(content js.Value) error {
	_, err := c.in("maybeCacheGeneratedSourceMap", 212, 9, func(x *goutil.Run) js.Value {
		if !c.coverage(x, 212, 21) && !c.enabled {
			return js.Value{}
		}
		sourceURL := x.Do(214, 21, func() (js.Value, error) { return c.sourceURLComment(content) })
		if x.Err != nil || sourceURL.IsNull() {
			return js.Value{}
		}
		y := &goutil.Run{L: c.l, F: c.f, Name: "maybeCacheGeneratedSourceMap"}
		y.Do(219, 5, func() (js.Value, error) {
			return c.in("maybeCacheSourceMap", 153, 18, func(z *goutil.Run) js.Value {
				c.cacheSourceMap(z, sourceURL, content, c.null, true, sourceURL, js.Value{})
				return js.Value{}
			})
		})
		if y.Err != nil {
			x.Fail(c.caught(y.Err))
		}
		return js.Value{}
	})
	return err
}

// sourceURLComment is extractSourceURLMagicComment(content): the URL of the last sourceURL comment,
// a file URL when it is a path, or null.
func (c *cacheLib) sourceURLComment(content js.Value) (js.Value, error) {
	return c.in("extractSourceURLMagicComment", 106, 18, func(x *goutil.Run) js.Value {
		u := c.magicComment(x, content, "sourceURL")
		if x.Err != nil || u.IsNull() {
			return u
		}
		if !leadingProtocol(u.String()) {
			u = x.Get(114, 46, x.Call(114, 17, c.pathToFileURL, js.Value{}, "pathToFileURL", u), "href")
		}
		return u
	})
}

// magicComment is the value of the last comment /\/[*/]#\s+name=([^\s]+)/g finds in content, as
// node's loop of RegExpPrototypeExec finds it, or null.
func (c *cacheLib) magicComment(x *goutil.Run, content js.Value, name string) js.Value {
	s := content
	if !s.IsString() {
		if s = x.ToStr(106, 18, content); x.Err != nil {
			return js.Value{}
		}
	}
	u, ok := lastMagicComment(s.String(), name+"=")
	if !ok {
		return c.null
	}
	v, err := c.r.ToValue(u)
	x.Fail(err)
	return v
}

// lastMagicComment scans text as a global /\/[*/]#\s+NAME([^\s]+)/ does, each search from the end
// of the last match, and is the last match's value.
func lastMagicComment(text, name string) (string, bool) {
	var last string
	found := false
	for i := 0; i+3 < len(text); {
		j := strings.Index(text[i:], "#")
		if j < 0 {
			break
		}
		at := i + j
		if at < 2 || text[at-2] != '/' || (text[at-1] != '/' && text[at-1] != '*') {
			i = at + 1
			continue
		}
		k := at + 1
		for k < len(text) {
			r, n := utf8.DecodeRuneInString(text[k:])
			if !isJSSpace(r) {
				break
			}
			k += n
		}
		if k == at+1 || !strings.HasPrefix(text[k:], name) {
			i = at + 1
			continue
		}
		v := k + len(name)
		e := v
		for e < len(text) {
			r, n := utf8.DecodeRuneInString(text[e:])
			if isJSSpace(r) {
				break
			}
			e += n
		}
		if e == v {
			i = at + 1
			continue
		}
		last, found, i = text[v:e], true, e
	}
	return last, found
}

// isJSSpace is a unit JS's \s matches: WhiteSpace or LineTerminator.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// leadingProtocol is /^\w+:\/\//.
func leadingProtocol(s string) bool {
	i := 0
	for i < len(s) && (s[i] == '_' || s[i] >= '0' && s[i] <= '9' || s[i]|0x20 >= 'a' && s[i]|0x20 <= 'z') {
		i++
	}
	return i > 0 && strings.HasPrefix(s[i:], "://")
}

// dataFromURL is dataFromUrl(sourceURL, sourceMappingURL): the map a data: URL holds, or the one in
// the file the URL names relative to sourceURL; null when there is none.
func (c *cacheLib) dataFromURL(sourceURL, sourceMappingURL js.Value) (js.Value, error) {
	return c.in("dataFromUrl", 236, 15, func(x *goutil.Run) js.Value {
		u := x.Call(236, 15, c.urlParse, js.Value{}, "URLParse", sourceMappingURL)
		if x.Err != nil {
			return js.Value{}
		}
		if !u.IsNullish() {
			if goutil.Is(x.Get(239, 17, u, "protocol"), "data:") {
				return x.Do(241, 16, func() (js.Value, error) {
					return c.fromDataURL(sourceURL, x.Get(241, 52, u, "pathname"))
				})
			}
			msg := x.Add(243, 15, x.Str("unknown protocol "), x.Get(243, 39, u, "protocol"))
			x.Do(243, 9, func() (js.Value, error) { return js.Value{}, c.debug.Log(msg) })
			return x.Null()
		}
		mapURL := x.Get(248, 55, x.Construct(248, 18, c.url, sourceMappingURL, sourceURL), "href")
		return x.Do(249, 10, func() (js.Value, error) { return c.fromFile(mapURL) })
	})
}

// fromFile is sourceMapFromFile(mapURL): the map in the file, its sources made absolute, or null
// when it cannot be read or parsed.
func (c *cacheLib) fromFile(mapURL js.Value) (js.Value, error) {
	r := c.r
	return c.in("sourceMapFromFile", 283, 24, func(x *goutil.Run) js.Value {
		y := &goutil.Run{L: c.l, F: c.f, Name: "sourceMapFromFile"}
		fs := y.Do(282, 16, func() (js.Value, error) { return builtin.Require(r, "fs") })
		path := y.Call(283, 37, c.fileURLToPath, js.Value{}, "fileURLToPath", mapURL)
		content := y.Invoke(283, 24, fs, "readFileSync", "fs.readFileSync", path, y.Str("utf8"))
		data := y.Call(284, 18, c.jsonParse, js.Value{}, "JSONParse", content)
		data = y.Do(285, 12, func() (js.Value, error) { return c.sourcesToAbsolute(mapURL, data) })
		if y.Err != nil {
			x.Fail(c.caught(y.Err))
			return x.Null()
		}
		return data
	})
}

// fromDataURL is sourceMapFromDataUrl(sourceURL, url): the map a data URL's application/json data
// holds, base64 or not, its sources made absolute; null for another type or JSON that fails.
func (c *cacheLib) fromDataURL(sourceURL, url js.Value) (js.Value, error) {
	return c.in("sourceMapFromDataUrl", 295, 34, func(x *goutil.Run) js.Value {
		s := url.String()
		if !url.IsString() {
			s = x.ToStr(295, 34, url).String()
		}
		parts := strings.Split(s, ",")
		format := parts[0]
		var data js.Value
		if len(parts) > 1 {
			data = x.Text(parts[1])
		}
		splitFormat := strings.Split(format, ";")
		contentType := splitFormat[0]
		base64 := splitFormat[len(splitFormat)-1] == "base64"
		if x.Err != nil {
			return js.Value{}
		}
		if contentType != "application/json" {
			msg := x.Text("unknown content-type " + contentType)
			x.Do(312, 5, func() (js.Value, error) { return js.Value{}, c.debug.Log(msg) })
			return x.Null()
		}
		decoded := data
		if base64 {
			b := x.Invoke(301, 14, c.buffer, "from", "Buffer.from", data, x.Str("base64"))
			decoded = x.Invoke(301, 35, b, "toString", "Buffer.from(...).toString", x.Str("utf8"))
		}
		if x.Err != nil {
			return js.Value{}
		}
		y := &goutil.Run{L: c.l, F: c.f, Name: "sourceMapFromDataUrl"}
		parsed := y.Call(303, 26, c.jsonParse, js.Value{}, "JSONParse", decoded)
		parsed = y.Do(304, 14, func() (js.Value, error) { return c.sourcesToAbsolute(sourceURL, parsed) })
		if y.Err != nil {
			x.Fail(c.caught(y.Err))
			return x.Null()
		}
		return parsed
	})
}

// sourcesToAbsolute(baseURL, data): data with each of its sources prefixed with its sourceRoot and
// made a URL, a file URL for an absolute path, else relative to baseURL; sourceRoot emptied.
func (c *cacheLib) sourcesToAbsolute(baseURL, data js.Value) (js.Value, error) {
	r := c.r
	return c.in("sourcesToAbsolute", 322, 31, func(x *goutil.Run) js.Value {
		each, err := r.NewScopedMethod("", 1, func(call js.FunctionCall) (js.Value, error) {
			source := call.Argument(0)
			return c.in("", 323, 14, func(y *goutil.Run) js.Value {
				root := y.Get(323, 20, data, "sourceRoot")
				if !root.ToBoolean() {
					root = y.Str("")
				}
				source = y.Add(323, 14, root, source)
				if y.Call(324, 9, c.isAbsolute, js.Value{}, "isAbsolute", source).ToBoolean() {
					return y.Get(325, 36, y.Call(325, 14, c.pathToFileURL, js.Value{}, "pathToFileURL", source), "href")
				}
				return y.Get(327, 37, y.Construct(327, 12, c.url, source, baseURL), "href")
			})
		})
		if x.Fail(err); err != nil {
			return js.Value{}
		}
		sources := x.Invoke(322, 31, x.Get(322, 23, data, "sources"), "map", "data.sources.map", each)
		x.Set(322, 16, data, "sources", sources)
		x.Set(331, 19, data, "sourceRoot", x.Str(""))
		return data
	})
}

// lineLengths(content): the length of each of content's lines in UTF-16 units, a line ending at \n,
// U+2028 or U+2029 (a \r stays in its line). Content that is no string is read as node reads it: its
// length, and the code points of its string.
func (c *cacheLib) lineLengths(content js.Value) (js.Value, error) {
	r := c.r
	s, size := content.String(), -1.0
	if !content.IsString() {
		v, err := c.in("lineLengths", 256, 33, func(x *goutil.Run) js.Value {
			size = x.Num(256, 33, x.Get(256, 33, content, "length"))
			return x.ToStr(260, 23, content)
		})
		if err != nil {
			return js.Value{}, err
		}
		s = v.String()
	}
	var lengths []js.Value
	n, units := 0, 0
	for i := 0; i < len(s) && (size < 0 || float64(units) < size); {
		u, w := wtf8Rune(s[i:])
		i += w
		if u == '\n' || u == 0x2028 || u == 0x2029 {
			lengths = append(lengths, r.Number(float64(n)))
			n, units = 0, units+1
			continue
		}
		k := 1
		if u >= 0x10000 {
			k = 2
		}
		if size >= 0 {
			k = min(k, int(size)-units)
		}
		n, units = n+k, units+k
	}
	for ; size >= 0 && float64(units) < size; units++ {
		n++
	}
	lengths = append(lengths, r.Number(float64(n)))
	return r.NewArray(lengths...)
}

// wtf8Rune is the code point s starts with and its width, a lone surrogate's included.
func wtf8Rune(s string) (rune, int) {
	if len(s) >= 3 && s[0] == 0xED && s[1] >= 0xA0 && s[1] <= 0xBF {
		return rune(0xD000 | rune(s[1]&0x3F)<<6 | rune(s[2]&0x3F)), 3
	}
	return utf8.DecodeRuneInString(s)
}

// findSourceMap(sourceURL): the SourceMap of the map cached for a path or URL, made once; undefined
// for none, for a builtin module's, and for anything that fails.
func (c *cacheLib) findSourceMapJS(call js.FunctionCall) (js.Value, error) {
	return c.findSourceMapOf(call.Argument(0))
}

func (c *cacheLib) findSourceMapOf(sourceURL js.Value) (js.Value, error) {
	r := c.r
	if !sourceURL.IsString() || strings.HasPrefix(sourceURL.String(), "node:") {
		return js.Value{}, nil
	}
	return c.in("findSourceMap", 378, 46, func(x *goutil.Run) js.Value {
		if !c.nodeModules && x.Call(378, 46, c.isUnderNodeModules, js.Value{}, "isUnderNodeModules", sourceURL).ToBoolean() {
			return js.Value{}
		}
		if c.sourceMap.IsUndefined() {
			m := x.Do(382, 17, func() (js.Value, error) { return builtin.Require(r, "internal/source_map/source_map") })
			if c.sourceMap = x.Get(382, 59, m, "SourceMap"); x.Err != nil {
				return js.Value{}
			}
			c.sourceMap = c.sourceMap.Keep()
		}
		y := &goutil.Run{L: c.l, F: c.f, Name: "findSourceMap"}
		u := sourceURL
		if !leadingProtocol(u.String()) {
			u = y.Get(386, 44, y.Call(386, 19, c.pathToFileURL, js.Value{}, "pathToFileURL", u), "href")
		}
		var entry js.Value
		if y.Err == nil {
			key := u.String()
			if e, ok := c.moduleCache().get(key); ok {
				entry = e
			}
			if entry.IsNullish() {
				entry = c.generated[key]
			}
		}
		var sm js.Value
		if y.Err == nil && !entry.IsNullish() {
			if data := y.Get(389, 16, entry, "data"); y.Err == nil && !data.IsNullish() {
				sm = y.Get(393, 27, entry, "sourceMap")
				if y.Err == nil && sm.IsUndefined() {
					opts := y.Object("lineLengths", y.Get(395, 66, entry, "lineLengths"))
					sm = y.Construct(395, 19, c.sourceMap, data, opts)
					y.Set(396, 23, entry, "sourceMap", sm)
				}
			}
		}
		if y.Err != nil {
			x.Fail(c.caught(y.Err))
			return js.Value{}
		}
		return sm
	})
}

// toObject is sourceMapCacheToObject(): each cached module map's line lengths, data and URL by the
// module's URL, for NODE_V8_COVERAGE; undefined when none was cached.
func (c *cacheLib) toObject(js.FunctionCall) (js.Value, error) {
	r := c.r
	m := c.moduleCache()
	if m.size() == 0 {
		return js.Value{}, nil
	}
	obj, err := r.NewObjectWith(c.null, nil, nil)
	if err != nil {
		return js.Value{}, err
	}
	err = m.each(func(k string, v js.Value) error {
		var vals [3]js.Value
		for i, key := range []string{"lineLengths", "data", "sourceMapURL"} {
			if vals[i], err = v.Get(key); err != nil {
				return err
			}
		}
		o, err := r.NewObjectWith(c.null, c.objKeys, vals[:])
		if err != nil {
			return err
		}
		return obj.Set(k, o)
	})
	return obj, err
}
