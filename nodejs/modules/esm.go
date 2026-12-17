package modules

import (
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const (
	formatsScript   = "node:internal/modules/esm/formats"
	getFormatScript = "node:internal/modules/esm/get_format"
)

func init() {
	register("internal/modules/esm/shared_constants", (*mod).sharedConstantsExports)
	register("internal/modules/esm/formats", (*mod).formatsExports)
	register("internal/modules/esm/get_format", (*mod).getFormatExports)
}

// esmMod is the state node's lib/internal/modules/esm files keep in module variables. What a
// caller hands them that is a string is matched in Go; anything else goes through the primordials
// node's code calls, which run its toString, getters and traps in V8's frames.
type esmMod struct {
	m                                    *mod
	formatsF, getFormatF, assertF, metaF *frames

	// getOptionValue's, which node's files read as they load; warp takes none of node's flags.
	wasm, addons, stripTypes, detect, metaResolve bool

	exec, startsWith, objectKeys, hasOwn js.Value // primordials
	includes, charCodeAt, slice          js.Value
	mimeRe, dataRe                       js.Value // formats' and get_format's regular expressions
	fileURLToPath, process               js.Value
	containsSyntax                       js.Value // contextify's containsModuleSyntax

	extensionFormatMap                  js.Value
	mimeToFormatFn, extensionlessFn     js.Value
	formatTypeMap, validateAttributesFn js.Value
	protocolHandlers, dataFn, fileFn    js.Value
	extnameFn, getFormatFn, noErrorsFn  js.Value
	importMetaFn                        js.Value
	resolveT                            *js.FunctionTemplate
	warned                              map[string]bool // get_format's typelessPackageJsonFilesWarnedAbout
}

func (m *mod) esmOf() (*esmMod, error) {
	if m.esm != nil {
		return m.esm, nil
	}
	r := m.r
	e := &esmMod{m: m, warned: map[string]bool{}, formatsF: newFrames(r, formatsScript),
		getFormatF: newFrames(r, getFormatScript), assertF: newFrames(r, assertScript), metaF: newFrames(r, metaScript)}
	opt := func(name string) bool {
		b, _ := builtin.OptionValue(name).(bool)
		return b
	}
	e.wasm, e.addons = opt("--experimental-wasm-modules"), opt("--experimental-addon-modules")
	e.stripTypes, e.detect = opt("--experimental-strip-types"), opt("--experimental-detect-module")
	e.metaResolve = opt("--experimental-import-meta-resolve")
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	var regExp js.Value
	for _, p := range []struct {
		dst  *js.Value
		name string
	}{
		{&e.exec, "RegExpPrototypeExec"}, {&e.startsWith, "StringPrototypeStartsWith"}, {&e.objectKeys, "ObjectKeys"},
		{&e.hasOwn, "ObjectPrototypeHasOwnProperty"}, {&e.includes, "StringPrototypeIncludes"},
		{&e.charCodeAt, "StringPrototypeCharCodeAt"}, {&e.slice, "StringPrototypeSlice"}, {&regExp, "RegExp"},
	} {
		if *p.dst, err = prim.Get(p.name); err != nil {
			return nil, err
		}
	}
	for _, re := range []struct {
		dst          *js.Value
		source, flag string
	}{
		{&e.mimeRe, `^\s*(text|application)\/javascript\s*(;\s*charset=utf-?8\s*)?$`, "i"},
		{&e.dataRe, `^([^/]+\/[^;,]+)(?:[^,]*?)(;base64)?,`, ""},
	} {
		if *re.dst, err = r.Construct(regExp, regExp, e.m.str(re.source), e.m.str(re.flag)); err != nil {
			return nil, err
		}
	}
	if e.fileURLToPath, err = m.url.Get("fileURLToPath"); err != nil {
		return nil, err
	}
	if e.process, err = builtin.Require(r, "process"); err != nil {
		return nil, err
	}
	contextify, err := builtin.Binding(r, "contextify")
	if err != nil {
		return nil, err
	}
	if e.containsSyntax, err = contextify.Get("containsModuleSyntax"); err != nil {
		return nil, err
	}
	if err := e.makeFormats(); err != nil {
		return nil, err
	}
	if err := e.makeGetFormat(); err != nil {
		return nil, err
	}
	if err := e.makeAssert(); err != nil {
		return nil, err
	}
	if err := e.makeImportMeta(); err != nil {
		return nil, err
	}
	m.esm = e
	return e, nil
}

func (m *mod) str(s string) js.Value {
	v, _ := m.r.ToValue(s)
	return v
}

// object is an object literal of the fields, in order, made from Go values (own data properties, as a
// literal defines them, whatever setters its prototype has): of prototype proto, or
// Object.prototype for the zero Value.
func (m *mod) object(proto js.Value, fields ...any) (js.Value, error) {
	var o js.Value
	var err error
	if proto == (js.Value{}) {
		o, err = m.r.NewObject()
	} else {
		o, err = m.r.NewObjectWithPrototype(proto)
	}
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(fields); i += 2 {
		v, err := m.r.ToValue(fields[i+1])
		if err != nil {
			return js.Value{}, err
		}
		if err := o.DefineDataProperty(fields[i].(string), v, true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// invoke is o[key](...args), or V8's TypeError naming o[key] by src, as the source spells it, when it
// is no function.
func (m *mod) invoke(o js.Value, key, src string, args ...js.Value) (js.Value, error) {
	f, err := goutil.Get(m.r, o, m.str(key))
	if err != nil {
		return js.Value{}, err
	}
	if !f.IsFunction() {
		return js.Value{}, m.r.ThrowTypeError("%s is not a function", src)
	}
	return m.r.Call(f, o, args...)
}

// function makes a strict-mode `function name(...)` of fn.
func (e *esmMod) function(dst *js.Value, name string, length int, fn js.Func) error {
	f, err := goutil.Function(e.m.r, name, length, fn)
	*dst = f
	return err
}

func (m *mod) sharedConstantsExports() (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v int
	}{{"WORKER_TO_MAIN_THREAD_NOTIFICATION", 0}, {"SHARED_MEMORY_BYTE_LENGTH", 4}} {
		if err := o.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// makeFormats makes formats' extensionFormatMap, mimeToFormat and getFormatOfExtensionlessFile.
func (e *esmMod) makeFormats() error {
	fields := []any{".cjs", "commonjs", ".js", "module", ".json", "json", ".mjs", "module"}
	if e.wasm {
		fields = append(fields, ".wasm", "wasm")
	}
	if e.addons {
		fields = append(fields, ".node", "addon")
	}
	if e.stripTypes {
		fields = append(fields, ".ts", "module-typescript", ".mts", "module-typescript", ".cts", "commonjs-typescript")
	}
	var err error
	if e.extensionFormatMap, err = e.m.object(e.m.null, fields...); err != nil {
		return err
	}
	if err := e.function(&e.mimeToFormatFn, "mimeToFormat", 1, e.mimeToFormatCall); err != nil {
		return err
	}
	return e.function(&e.extensionlessFn, "getFormatOfExtensionlessFile", 1, func(c js.FunctionCall) (out js.Value, err error) {
		err = e.formatsF.Method("getFormatOfExtensionlessFile", 60, 3, c.This, e.extensionlessFn, func() (err error) {
			out, err = e.extensionless(c.Argument(0))
			return err
		})
		return out, err
	})
}

func (m *mod) formatsExports() (js.Value, error) {
	e, err := m.esmOf()
	if err != nil {
		return js.Value{}, err
	}
	return e.m.object(js.Value{}, "extensionFormatMap", e.extensionFormatMap,
		"getFormatOfExtensionlessFile", e.extensionlessFn, "mimeToFormat", e.mimeToFormatFn)
}

func (e *esmMod) mimeToFormatCall(c js.FunctionCall) (js.Value, error) {
	mime := c.Argument(0)
	if !mime.IsObject() && !mime.IsSymbol() {
		s, err := mime.ToString()
		if err != nil {
			return js.Value{}, err
		}
		return e.mimeToFormat(s, mime.IsString()), nil
	}
	var out js.Value
	err := e.formatsF.Method("mimeToFormat", 43, 5, c.This, e.mimeToFormatFn, func() error {
		match, err := e.m.r.Call(e.exec, js.Value{}, e.mimeRe, mime)
		if err != nil {
			return err
		}
		out = e.m.null
		if !match.IsNull() {
			out = e.m.str("module")
		}
		return nil
	})
	return out, err
}

// mimeToFormat is node's mimeToFormat(mime) of mime as a string (isString: it was one, which the
// comparisons with node's MIME types ask).
func (e *esmMod) mimeToFormat(mime string, isString bool) js.Value {
	switch {
	case javaScriptMIME(mime):
		return e.m.str("module")
	case isString && mime == "application/json":
		return e.m.str("json")
	case isString && e.wasm && mime == "application/wasm":
		return e.m.str("wasm")
	}
	return e.m.null
}

// javaScriptMIME is /^\s*(text|application)\/javascript\s*(;\s*charset=utf-?8\s*)?$/i.test(s): the
// flag folds ASCII letters only, as a regular expression without u folds no other letter into one.
func javaScriptMIME(s string) bool {
	s = trimJSSpace(s)
	switch {
	case hasASCIIPrefixFold(s, "text/"):
		s = s[len("text/"):]
	case hasASCIIPrefixFold(s, "application/"):
		s = s[len("application/"):]
	default:
		return false
	}
	if !hasASCIIPrefixFold(s, "javascript") {
		return false
	}
	s = trimJSSpace(s[len("javascript"):])
	if s == "" {
		return true
	}
	if s[0] != ';' {
		return false
	}
	s = trimJSSpace(s[1:])
	if !hasASCIIPrefixFold(s, "charset=utf") {
		return false
	}
	s = strings.TrimPrefix(s[len("charset=utf"):], "-")
	return strings.HasPrefix(s, "8") && trimJSSpace(s[1:]) == ""
}

func hasASCIIPrefixFold(s, prefix string) bool {
	if len(s) < len(prefix) {
		return false
	}
	for i := range len(prefix) {
		c := s[i]
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != prefix[i] {
			return false
		}
	}
	return true
}

// trimJSSpace drops what \s matches from the start of s: ECMAScript's WhiteSpace and
// LineTerminator.
func trimJSSpace(s string) string {
	for s != "" {
		c, n := utf8.DecodeRuneInString(s)
		switch {
		case c == '\t', c == '\n', c == '\v', c == '\f', c == '\r', c == ' ', c == 0xa0, c == 0x1680,
			0x2000 <= c && c <= 0x200a, c == 0x2028, c == 0x2029, c == 0x202f, c == 0x205f, c == 0x3000, c == 0xfeff:
			s = s[n:]
		default:
			return s
		}
	}
	return s
}

// extensionless is node's getFormatOfExtensionlessFile(url), in its frame: wasm when the flag is
// on and the file starts as a Wasm module does.
func (e *esmMod) extensionless(url js.Value) (js.Value, error) {
	if !e.wasm {
		return e.m.str("module"), nil
	}
	r := e.m.r
	utils, err := builtin.Require(r, "internal/fs/utils")
	if err != nil {
		return js.Value{}, err
	}
	validated, err := utils.Get("getValidatedPath")
	if err != nil {
		return js.Value{}, err
	}
	e.formatsF.At("getFormatOfExtensionlessFile", 61, 16)
	path, err := r.Call(validated, js.Value{}, url)
	if err != nil {
		return js.Value{}, err
	}
	e.formatsF.At("getFormatOfExtensionlessFile", 62, 22)
	fn, err := e.m.fsBinding.Get("getFormatOfExtensionlessFile")
	if err != nil {
		return js.Value{}, err
	}
	got, err := r.Call(fn, e.m.fsBinding, path)
	if err != nil {
		return js.Value{}, err
	}
	constants, err := builtin.Binding(r, "constants")
	if err != nil {
		return js.Value{}, err
	}
	fsConstants, err := constants.Get("fs")
	if err != nil {
		return js.Value{}, err
	}
	wasm, err := fsConstants.Get("EXTENSIONLESS_FORMAT_WASM")
	if err != nil {
		return js.Value{}, err
	}
	if got.StrictEquals(wasm) {
		return e.m.str("wasm"), nil
	}
	return e.m.str("module"), nil
}

// makeGetFormat makes get_format's functions, and its protocolHandlers: an object of null prototype
// holding the handlers under their protocols, the receiver of their calls.
func (e *esmMod) makeGetFormat() error {
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&e.dataFn, "getDataProtocolModuleFormat", 1, e.dataCall},
		{&e.fileFn, "getFileProtocolModuleFormat", 1, e.fileCall},
		{&e.extnameFn, "extname", 1, e.extnameCall},
		{&e.getFormatFn, "defaultGetFormat", 2, func(c js.FunctionCall) (js.Value, error) {
			return e.defaultGetFormat(c, e.getFormatFn, "defaultGetFormat", 205, 209, false)
		}},
		{&e.noErrorsFn, "defaultGetFormatWithoutErrors", 2, func(c js.FunctionCall) (js.Value, error) {
			return e.defaultGetFormat(c, e.noErrorsFn, "defaultGetFormatWithoutErrors", 192, 196, true)
		}},
	} {
		if err := e.function(f.dst, f.name, f.length, f.fn); err != nil {
			return err
		}
	}
	node, err := e.m.r.NewScopedMethod("node:", 0, func(js.FunctionCall) (js.Value, error) { return e.m.str("builtin"), nil })
	if err != nil {
		return err
	}
	e.protocolHandlers, err = e.m.object(e.m.null, "data:", e.dataFn, "file:", e.fileFn, "node:", node)
	return err
}

func (m *mod) getFormatExports() (js.Value, error) {
	e, err := m.esmOf()
	if err != nil {
		return js.Value{}, err
	}
	return e.m.object(js.Value{}, "defaultGetFormat", e.getFormatFn, "defaultGetFormatWithoutErrors", e.noErrorsFn,
		"extensionFormatMap", e.extensionFormatMap, "extname", e.extnameFn)
}

// defaultGetFormat is node's defaultGetFormat(url, context) (or defaultGetFormatWithoutErrors, whose
// lines are protocolLine and callLine): the handler of url's protocol, called.
func (e *esmMod) defaultGetFormat(c js.FunctionCall, callee js.Value, name string, protocolLine, callLine int,
	ignoreErrors bool) (js.Value, error) {
	r := e.m.r
	var out js.Value
	err := e.getFormatF.Method(name, protocolLine, 24, c.This, callee, func() error {
		url, context := c.Argument(0), c.Argument(1)
		protocol, err := goutil.Get(r, url, e.m.str("protocol"))
		if err != nil {
			return err
		}
		ignore := r.Bool(ignoreErrors)
		if protocol.IsString() {
			out = e.m.null
			switch protocol.String() {
			case "data:":
				e.getFormatF.At(name, callLine, 36)
				out, err = e.dataFormat(e.protocolHandlers, url)
			case "file:":
				e.getFormatF.At(name, callLine, 36)
				out, err = e.fileFormat(e.protocolHandlers, url, context, ignore)
			case "node:":
				out = e.m.str("builtin")
			}
			return err
		}
		e.getFormatF.At(name, protocolLine+1, 8)
		has, err := r.Call(e.hasOwn, js.Value{}, e.protocolHandlers, protocol)
		if err != nil || !has.ToBoolean() {
			out = e.m.null
			return err
		}
		e.getFormatF.At(name, callLine, 26)
		handler, err := e.protocolHandlers.GetKey(protocol)
		if err != nil {
			return err
		}
		e.getFormatF.At(name, callLine, 36)
		out, err = r.Call(handler, e.protocolHandlers, url, context, ignore)
		return err
	})
	return out, err
}

func (e *esmMod) dataCall(c js.FunctionCall) (js.Value, error) {
	return e.dataFormat(c.This, c.Argument(0))
}

// dataFormat is node's getDataProtocolModuleFormat(parsed), called on this: the format of the MIME
// type parsed's path starts with.
func (e *esmMod) dataFormat(this, parsed js.Value) (js.Value, error) {
	r := e.m.r
	var out js.Value
	err := e.getFormatF.Method("getDataProtocolModuleFormat", 49, 12, this, e.dataFn, func() error {
		pathname, err := goutil.Get(r, parsed, e.m.str("pathname"))
		if err != nil {
			return err
		}
		if !pathname.IsObject() && !pathname.IsSymbol() {
			s, err := pathname.ToString()
			if err != nil {
				return err
			}
			out = e.m.null
			if mime, ok := dataMIME(s); ok {
				out = e.mimeToFormat(mime, true)
			}
			return nil
		}
		e.getFormatF.At("getDataProtocolModuleFormat", 47, 23)
		match, err := r.Call(e.exec, js.Value{}, e.dataRe, pathname)
		if err != nil {
			return err
		}
		if match.IsNull() {
			out = e.m.null
			return nil
		}
		mime, err := match.Get("1")
		if err != nil {
			return err
		}
		out = e.mimeToFormat(mime.String(), true)
		return nil
	})
	return out, err
}

// dataMIME is the MIME type /^([^/]+\/[^;,]+)(?:[^,]*?)(;base64)?,/ takes from the start of a data:
// URL's path, ok false where it does not match.
func dataMIME(s string) (string, bool) {
	slash := strings.IndexByte(s, '/')
	if slash < 1 {
		return "", false
	}
	end := slash + 1
	for end < len(s) && s[end] != ';' && s[end] != ',' {
		end++
	}
	if end == slash+1 || strings.IndexByte(s[end:], ',') < 0 {
		return "", false
	}
	return s[:end], true
}

func (e *esmMod) extnameCall(c js.FunctionCall) (js.Value, error) {
	var out js.Value
	err := e.getFormatF.Method("extname", 66, 11, c.This, e.extnameFn, func() (err error) {
		out, err = e.extname(c.Argument(0))
		return err
	})
	return out, err
}

// extnameIn is a plain call of extname(url), in its frame.
func (e *esmMod) extnameIn(url js.Value) (out js.Value, err error) {
	err = e.getFormatF.In("extname", 66, 11, func() (err error) {
		out, err = e.extname(url)
		return err
	})
	return out, err
}

// extname is node's extname(url): the extension of url's path, from its last dot after its last
// slash, or "".
func (e *esmMod) extname(url js.Value) (js.Value, error) {
	r := e.m.r
	pathname, err := goutil.Destructure(r, url, "pathname", "url")
	if err != nil {
		return js.Value{}, err
	}
	if pathname.IsString() {
		s := pathname.String()
		for i := len(s) - 1; i > 0; i-- {
			switch s[i] {
			case '/':
				return e.m.str(""), nil
			case '.':
				if s[i-1] == '/' {
					return e.m.str(""), nil
				}
				return e.m.str(s[i:]), nil
			}
		}
		return e.m.str(""), nil
	}
	e.getFormatF.At("extname", 67, 25)
	length, err := goutil.Get(r, pathname, e.m.str("length"))
	if err != nil {
		return js.Value{}, err
	}
	n, err := length.ToNumber()
	if err != nil {
		return js.Value{}, err
	}
	code := func(i float64) (float64, error) {
		c, err := r.Call(e.charCodeAt, js.Value{}, pathname, r.Number(i))
		if err != nil {
			return 0, err
		}
		return c.ToNumber()
	}
	for i := n - 1; i > 0; i-- {
		e.getFormatF.At("extname", 68, 13)
		c, err := code(i)
		if err != nil {
			return js.Value{}, err
		}
		switch c {
		case '/':
			return e.m.str(""), nil
		case '.':
			e.getFormatF.At("extname", 73, 16)
			prev, err := code(i - 1)
			if err != nil || prev == '/' {
				return e.m.str(""), err
			}
			e.getFormatF.At("extname", 73, 81)
			return r.Call(e.slice, js.Value{}, pathname, r.Number(i))
		}
	}
	return e.m.str(""), nil
}

func (e *esmMod) fileCall(c js.FunctionCall) (js.Value, error) {
	return e.fileFormat(c.This, c.Argument(0), c.Argument(1), c.Argument(2))
}

// fileFormat is node's getFileProtocolModuleFormat(url, context = { __proto__: null }, ignoreErrors),
// called on this: the format of a file: URL by its extension, its package's type and its source.
func (e *esmMod) fileFormat(this, url, context, ignoreErrors js.Value) (js.Value, error) {
	var out js.Value
	err := e.getFormatF.Method("getFileProtocolModuleFormat", 112, 11, this, e.fileFn, func() (err error) {
		out, err = e.fileFormatIn(url, context, ignoreErrors)
		return err
	})
	return out, err
}

func (e *esmMod) fileFormatIn(url, context, ignoreErrors js.Value) (js.Value, error) {
	const fn = "getFileProtocolModuleFormat"
	r, f := e.m.r, e.getFormatF
	var source js.Value
	if !context.IsUndefined() {
		var err error
		if source, err = goutil.Destructure(r, context, "source", "context"); err != nil {
			return js.Value{}, err
		}
	}
	f.At(fn, 113, 15)
	extV, err := e.extnameIn(url)
	if err != nil {
		return js.Value{}, err
	}
	p, err := e.m.pjsonOf()
	if err != nil {
		return js.Value{}, err
	}
	// scope is getPackageScopeConfig(url)'s type, pjsonPath and exists.
	scope := func(line int) (typ, pjsonPath js.Value, exists bool, err error) {
		f.At(fn, line, 72)
		config, err := p.scopeConfigIn(url)
		if err != nil {
			return
		}
		if typ, err = config.Get("type"); err != nil {
			return
		}
		if pjsonPath, err = config.Get("pjsonPath"); err != nil {
			return
		}
		ex, err := config.Get("exists")
		return typ, pjsonPath, ex.ToBoolean(), err
	}
	ext := extV.String()
	switch {
	case ext == ".js":
		typ, pjsonPath, exists, err := scope(116)
		if err != nil || !isNone(typ) {
			return typ, err
		}
		f.At(fn, 125, 20)
		format, err := e.detectModuleFormat(source, url)
		if err != nil {
			return js.Value{}, err
		}
		if format.String() == "module" && exists {
			f.At(fn, 129, 7)
			if err := e.warnTypeless(pjsonPath, url); err != nil {
				return js.Value{}, err
			}
		}
		return format, nil
	case ext == ".ts" && e.stripTypes:
		typ, pjsonPath, exists, err := scope(134)
		if err != nil {
			return js.Value{}, err
		}
		if !isNone(typ) {
			s, err := typ.ToString()
			return e.m.str(s + "-typescript"), err
		}
		if !source.ToBoolean() {
			return e.m.null, nil
		}
		parsed, err := e.stripTypeScript(source, url)
		if err != nil {
			return js.Value{}, err
		}
		f.At(fn, 147, 28)
		detected, err := e.detectModuleFormat(parsed, url)
		if err != nil {
			return js.Value{}, err
		}
		format := detected.String() + "-typescript"
		if format == "module-typescript" && exists {
			f.At(fn, 152, 7)
			if err := e.warnTypeless(pjsonPath, url); err != nil {
				return js.Value{}, err
			}
		}
		return e.m.str(format), nil
	case ext == "":
		f.At(fn, 158, 25)
		typ, err := p.packageTypeIn(url)
		if err != nil {
			return js.Value{}, err
		}
		if typ.IsString() && typ.String() == "module" {
			f.At(fn, 160, 14)
			return e.extensionlessIn(url)
		}
		if !isNone(typ) {
			return typ, nil
		}
		if !source.ToBoolean() {
			return e.m.null, nil
		}
		f.At(fn, 170, 20)
		format, err := e.extensionlessIn(url)
		if err != nil || format.String() == "wasm" {
			return format, err
		}
		f.At(fn, 174, 12)
		return e.detectModuleFormat(source, url)
	}
	f.At(fn, 177, 36)
	format, err := e.extensionFormatMap.Get(ext)
	if err != nil || format.ToBoolean() {
		return format, err
	}
	if ignoreErrors.ToBoolean() {
		return js.Value{}, nil
	}
	f.At(fn, 182, 20)
	filepath, err := r.Call(e.fileURLToPath, js.Value{}, url)
	if err != nil {
		return js.Value{}, err
	}
	f.At(fn, 183, 9)
	return js.Value{}, nerrors.ThrowNew(r, "", "ERR_UNKNOWN_FILE_EXTENSION", ext, filepath)
}

// isNone is packageType === 'none'.
func isNone(typ js.Value) bool { return typ.IsString() && typ.String() == "none" }

// extensionlessIn is a plain call of formats' getFormatOfExtensionlessFile(url), in its frame.
func (e *esmMod) extensionlessIn(url js.Value) (out js.Value, err error) {
	err = e.formatsF.In("getFormatOfExtensionlessFile", 60, 3, func() (err error) {
		out, err = e.extensionless(url)
		return err
	})
	return out, err
}

// stripTypeScript is getFileProtocolModuleFormat's
// stripTypeScriptModuleTypes(stringify(source), fileURLToPath(url)).
func (e *esmMod) stripTypeScript(source, url js.Value) (js.Value, error) {
	const fn = "getFileProtocolModuleFormat"
	r, f := e.m.r, e.getFormatF
	helpers, err := builtin.Require(r, "internal/modules/helpers")
	if err != nil {
		return js.Value{}, err
	}
	stringify, err := helpers.Get("stringify")
	if err != nil {
		return js.Value{}, err
	}
	ts, err := builtin.Require(r, "internal/modules/typescript")
	if err != nil {
		return js.Value{}, err
	}
	strip, err := ts.Get("stripTypeScriptModuleTypes")
	if err != nil {
		return js.Value{}, err
	}
	f.At(fn, 145, 31)
	s, err := r.Call(stringify, js.Value{}, source)
	if err != nil {
		return js.Value{}, err
	}
	f.At(fn, 146, 72)
	path, err := r.Call(e.fileURLToPath, js.Value{}, url)
	if err != nil {
		return js.Value{}, err
	}
	f.At(fn, 146, 26)
	return r.Call(strip, js.Value{}, s, path)
}

// detectModuleFormat is node's detectModuleFormat(source, url), in its frame: what an ambiguous
// source is by its syntax.
func (e *esmMod) detectModuleFormat(source, url js.Value) (out js.Value, err error) {
	if !source.ToBoolean() {
		if e.detect {
			return e.m.null, nil
		}
		return e.m.str("commonjs"), nil
	}
	if !e.detect {
		return e.m.str("commonjs"), nil
	}
	const fn = "detectModuleFormat"
	r, f := e.m.r, e.getFormatF
	err = f.In(fn, 39, 34, func() error {
		s := source
		if !s.IsString() {
			str, err := s.ToString()
			if err != nil {
				return err
			}
			s = e.m.str(str)
		}
		f.At(fn, 39, 44)
		path, err := r.Call(e.fileURLToPath, js.Value{}, url)
		if err != nil {
			return err
		}
		f.At(fn, 39, 10)
		has, err := r.Call(e.containsSyntax, js.Value{}, s, path, url)
		if err != nil {
			return err
		}
		out = e.m.str("commonjs")
		if has.ToBoolean() {
			out = e.m.str("module")
		}
		return nil
	})
	return out, err
}

// warnTypeless is node's warnTypelessPackageJsonFile(pjsonPath, url), in its frame: the warning, once
// for each package.json, that a module of a package with no type has ES module syntax.
func (e *esmMod) warnTypeless(pjsonPath, url js.Value) error {
	const fn = "warnTypelessPackageJsonFile"
	r, f := e.m.r, e.getFormatF
	return f.In(fn, 94, 8, func() error {
		under, err := e.underNodeModules(url)
		if err != nil || under || e.warned[pjsonPath.String()] {
			return err
		}
		f.At(fn, 95, 39)
		u, err := url.ToString()
		if err != nil {
			return err
		}
		warning := "Module type of " + u + " is not specified and it doesn't parse as CommonJS.\n" +
			"Reparsing as ES module because module syntax was detected. This incurs a performance overhead.\n" +
			`To eliminate this warning, add "type": "module" to ` + pjsonPath.String() + "."
		options, err := e.m.object(js.Value{}, "code", "MODULE_TYPELESS_PACKAGE_JSON")
		if err != nil {
			return err
		}
		f.At(fn, 98, 13)
		emit, err := goutil.Get(r, e.process, e.m.str("emitWarning"))
		if err != nil {
			return err
		}
		if _, err := r.Call(emit, e.process, e.m.str(warning), options); err != nil {
			return err
		}
		e.warned[pjsonPath.String()] = true
		return nil
	})
}

// underNodeModules is node's underNodeModules(url), in its frame: whether a file: URL's path has a
// node_modules folder.
func (e *esmMod) underNodeModules(url js.Value) (under bool, err error) {
	const fn = "underNodeModules"
	r, f := e.m.r, e.getFormatF
	err = f.In(fn, 86, 11, func() error {
		protocol, err := goutil.Get(r, url, e.m.str("protocol"))
		if err != nil || !protocol.IsString() || protocol.String() != "file:" {
			return err
		}
		f.At(fn, 88, 38)
		pathname, err := goutil.Get(r, url, e.m.str("pathname"))
		if err != nil {
			return err
		}
		if pathname.IsString() {
			under = strings.Contains(pathname.String(), "/node_modules/")
			return nil
		}
		f.At(fn, 88, 10)
		has, err := r.Call(e.includes, js.Value{}, pathname, e.m.str("/node_modules/"))
		under = has.ToBoolean()
		return err
	})
	return under, err
}

// privateField is this.#name: this's private p, or the TypeError reading it off an object of another
// class throws.
func privateField(r *js.Runtime, this js.Value, p js.Private, name string) (js.Value, error) {
	if !this.IsObject() || !this.HasPrivate(p) {
		return js.Value{}, r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", name)
	}
	return this.GetPrivate(p)
}

// initPrivate is a class field's definition of this.#name.
func initPrivate(r *js.Runtime, this js.Value, p js.Private, name string, v js.Value) error {
	if this.HasPrivate(p) {
		return r.ThrowTypeError("Cannot initialize %s twice on the same object", name)
	}
	return this.SetPrivate(p, v)
}
