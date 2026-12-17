package modules

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const loadScript = "node:internal/modules/esm/load"

func init() { register("internal/modules/esm/load", (*mod).loadExports) }

// esmLoad is node's esm/load: the default load hook, which reads a module's source and settles its
// format, and its sync twin.
type esmLoad struct {
	m *mod
	f *frames

	defaultLoadFn, defaultLoadSyncFn, getSourceSyncFn, throwUnknownFn js.Value

	getFormat, validateAttributes, emitImportAssertionWarning js.Value
	readFileSync, bufferFrom, urlCtor, dataURLProcessor       js.Value
	regExpExec, dataURL                                       js.Value // dataURL is throwUnknownModuleFormat's pattern
}

func (m *mod) loadExports() (js.Value, error) {
	r := m.r
	l := &esmLoad{m: m, f: newFrames(r, loadScript)}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	mods := map[string]js.Value{}
	for _, id := range []string{"internal/modules/esm/get_format", "internal/modules/esm/assert", "fs", "buffer",
		"internal/url", "internal/errors", "internal/data_url"} {
		if mods[id], err = builtin.Require(r, id); err != nil {
			return js.Value{}, err
		}
	}
	buffer, err := mods["buffer"].Get("Buffer")
	if err != nil {
		return js.Value{}, err
	}
	for _, p := range []struct {
		dst  *js.Value
		from js.Value
		name string
	}{
		{&l.regExpExec, prim, "RegExpPrototypeExec"},
		{&l.getFormat, mods["internal/modules/esm/get_format"], "defaultGetFormat"},
		{&l.validateAttributes, mods["internal/modules/esm/assert"], "validateAttributes"},
		{&l.emitImportAssertionWarning, mods["internal/modules/esm/assert"], "emitImportAssertionWarning"},
		{&l.readFileSync, mods["fs"], "readFileSync"},
		{&l.bufferFrom, buffer, "from"},
		{&l.urlCtor, mods["internal/url"], "URL"},
		{&l.dataURLProcessor, mods["internal/data_url"], "dataURLProcessor"},
	} {
		if *p.dst, err = p.from.Get(p.name); err != nil {
			return js.Value{}, err
		}
	}
	regExp, err := prim.Get("RegExp")
	if err != nil {
		return js.Value{}, err
	}
	if l.dataURL, err = r.Construct(regExp, js.Value{}, m.str(`^data:([^/]+\/[^;,]+)(?:[^,]*?)(;base64)?,`)); err != nil {
		return js.Value{}, err
	}
	if l.defaultLoadFn, err = goutil.AsyncFunction(r, "defaultLoad", 1, l.defaultLoad); err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&l.defaultLoadSyncFn, "defaultLoadSync", 1, l.defaultLoadSync},
		{&l.getSourceSyncFn, "getSourceSync", 2, func(c js.FunctionCall) (js.Value, error) {
			return l.getSourceSync(c.This, c.Argument(0))
		}},
		{&l.throwUnknownFn, "throwUnknownModuleFormat", 2, l.throwUnknownModuleFormat},
	} {
		if *f.dst, err = goutil.Function(r, f.name, f.length, f.fn); err != nil {
			return js.Value{}, err
		}
	}
	return m.object(js.Value{}, "defaultLoad", l.defaultLoadFn, "defaultLoadSync", l.defaultLoadSyncFn,
		"getSourceSync", l.getSourceSyncFn, "throwUnknownModuleFormat", l.throwUnknownFn)
}

// is reports whether v is the string s.
func is(v js.Value, s string) bool { return v.IsString() && v.String() == s }

// defaultLoad is node's default load hook, async defaultLoad(url, context = kEmptyObject): the
// module's source, read unless the context has it or the format needs none, and its format.
func (l *esmLoad) defaultLoad(c js.FunctionCall) (js.Value, error) {
	const fn = "defaultLoad"
	r := l.m.r
	url, context, this := c.Argument(0).Keep(), c.Argument(1).Keep(), c.This.Keep()
	if context.IsUndefined() {
		context = l.m.emptyObject
	}
	return l.m.callAsync(l.f.Site(fn, 86, 5), this, l.defaultLoadFn, func(a asyncCall) error {
		responseURL := url
		importAttributes, err := goutil.Destructure(r, context, "importAttributes", "context")
		if err != nil {
			return err
		}
		l.f.At(fn, 87, 5)
		format, err := context.Get("format")
		if err != nil {
			return err
		}
		l.f.At(fn, 88, 5)
		source, err := context.Get("source")
		if err != nil {
			return err
		}
		if importAttributes.IsNullish() {
			l.f.At(fn, 91, 56)
			has, err := context.Has("importAttributes")
			if err != nil {
				return err
			}
			if !has {
				l.f.At(fn, 91, 90)
				if has, err = context.Has("importAssertions"); err != nil {
					return err
				}
				if has {
					if context, importAttributes, err = l.assertions(context); err != nil {
						return err
					}
				}
			}
		}
		context, importAttributes, format, source = context.Keep(), importAttributes.Keep(), format.Keep(), source.Keep()
		l.f.At(fn, 101, 23)
		urlInstance, err := r.Construct(l.urlCtor, js.Value{}, url)
		if err != nil {
			return err
		}
		urlInstance = urlInstance.Keep()
		l.f.At(fn, 103, 3)
		if err := l.throwIfUnsupportedURLScheme(urlInstance); err != nil {
			return err
		}
		finish := func() error {
			l.f.At(fn, 129, 3)
			if _, err := r.Call(l.validateAttributes, js.Value{}, url, format, importAttributes); err != nil {
				return err
			}
			out, err := l.m.object(l.m.null, "format", format, "responseURL", responseURL, "source", source)
			if err != nil {
				return err
			}
			return a.ret(out)
		}
		getFormat := func() error {
			if !format.IsNullish() {
				return finish()
			}
			l.f.At(fn, 119, 22)
			v, err := r.Call(l.getFormat, js.Value{}, urlInstance, context)
			if err != nil {
				return err
			}
			return a.then(v, l.f.Site(fn, 119, 16), this, func(v js.Value) error {
				if format = v.Keep(); is(format, "commonjs") {
					source = l.m.null
				}
				return finish()
			})
		}
		l.f.At(fn, 105, 19)
		protocol, err := goutil.Get(r, urlInstance, l.m.str("protocol"))
		if err != nil {
			return err
		}
		switch {
		case is(protocol, "node:"):
			source = l.m.null
			if format.IsNullish() {
				format = l.m.str("builtin")
			}
		case is(format, "addon"):
			source = l.m.null
		case !is(format, "commonjs"):
			if !source.IsNullish() {
				return getFormat()
			}
			l.f.At(fn, 113, 40)
			p, err := l.getSource(urlInstance, context)
			if err != nil {
				return err
			}
			return a.then(p, l.f.Site(fn, 113, 34), this, func(res js.Value) error {
				l.f.At(fn, 113, 7)
				v, err := res.Get("responseURL")
				if err != nil {
					return err
				}
				if source, err = res.Get("source"); err != nil {
					return err
				}
				responseURL, source = v.Keep(), source.Keep()
				var proto js.Value // a primitive __proto__ in a literal leaves Object.prototype
				if context.IsObject() {
					proto = context
				}
				if context, err = l.m.object(proto, "source", source); err != nil {
					return err
				}
				context = context.Keep()
				return getFormat()
			})
		}
		return finish()
	})
}

// assertions is defaultLoad's alias of a context's importAssertions as its importAttributes: the
// warning, then context spread into a new one with the attributes.
func (l *esmLoad) assertions(context js.Value) (js.Value, js.Value, error) {
	const fn = "defaultLoad"
	r := l.m.r
	l.f.At(fn, 92, 5)
	if !l.emitImportAssertionWarning.IsFunction() {
		return js.Value{}, js.Value{}, r.ThrowTypeError("emitImportAssertionWarning is not a function")
	}
	if _, err := r.Call(l.emitImportAssertionWarning, js.Value{}); err != nil {
		return js.Value{}, js.Value{}, err
	}
	l.f.At(fn, 93, 32)
	attributes, err := goutil.Get(r, context, l.m.str("importAssertions"))
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	l.f.At(fn, 96, 7)
	spread, err := r.NewObject()
	if err != nil {
		return js.Value{}, js.Value{}, err
	}
	if err := spread.CopyDataProperties(context); err != nil {
		return js.Value{}, js.Value{}, err
	}
	return spread, attributes, spread.DefineDataProperty("importAttributes", attributes, true, true, true)
}

// getSource is async getSource(url, context): a file's bytes, read with fs/promises' readFile, or a
// data: URL's body.
func (l *esmLoad) getSource(url, context js.Value) (js.Value, error) {
	const fn = "getSource"
	r := l.m.r
	return l.m.callAsync(l.f.Site(fn, 33, 11), js.Value{}, js.Value{}, func(a asyncCall) error {
		protocol, err := goutil.Destructure(r, url, "protocol", "url")
		if err != nil {
			return err
		}
		l.f.At(fn, 33, 21)
		responseURL, err := url.Get("href")
		if err != nil {
			return err
		}
		var source js.Value
		switch {
		case is(protocol, "file:"):
			promises, err := builtin.Require(r, "internal/fs/promises")
			if err != nil {
				return err
			}
			exports, err := promises.Get("exports")
			if err != nil {
				return err
			}
			readFile, err := exports.Get("readFile")
			if err != nil {
				return err
			}
			l.f.At(fn, 38, 20)
			p, err := r.Call(readFile, js.Value{}, url)
			if err != nil {
				return err
			}
			responseURL = responseURL.Keep()
			return a.then(p, l.f.Site(fn, 38, 14), js.Value{}, func(source js.Value) error {
				out, err := l.m.object(l.m.null, "responseURL", responseURL, "source", source)
				if err != nil {
					return err
				}
				return a.ret(out)
			})
		case is(protocol, "data:"):
			if source, err = l.dataSource(fn, 40, url, responseURL, l.m.null); err != nil {
				return err
			}
		default:
			l.f.At(fn, 47, 11)
			return l.unsupported(url, "file", "data")
		}
		out, err := l.m.object(l.m.null, "responseURL", responseURL, "source", source)
		if err != nil {
			return err
		}
		return a.ret(out)
	})
}

// dataSource is getSource's and getSourceSync's data: branch at line: dataURLProcessor(url), and
// the body of what it makes as a Buffer, or new ERR_INVALID_URL(responseURL, ...base) thrown.
func (l *esmLoad) dataSource(fn string, line int, url, responseURL js.Value, base ...js.Value) (js.Value, error) {
	r := l.m.r
	l.f.At(fn, line, 20)
	result, err := r.Call(l.dataURLProcessor, js.Value{}, url)
	if err != nil {
		return js.Value{}, err
	}
	if is(result, "failure") {
		l.f.At(fn, line+2, 13)
		args := []any{responseURL}
		for _, b := range base {
			args = append(args, b)
		}
		return js.Value{}, nerrors.ThrowNew(r, "", "ERR_INVALID_URL", args...)
	}
	l.f.At(fn, line+4, 32)
	body, err := goutil.Get(r, result, l.m.str("body"))
	if err != nil {
		return js.Value{}, err
	}
	l.f.At(fn, line+4, 14)
	return r.Call(l.bufferFrom, js.Value{}, body)
}

// unsupported throws new ERR_UNSUPPORTED_ESM_URL_SCHEME(url, schemes).
func (l *esmLoad) unsupported(url js.Value, schemes ...string) error {
	r := l.m.r
	list := make([]js.Value, len(schemes))
	for i, s := range schemes {
		list[i] = l.m.str(s)
	}
	arr, err := r.NewArray(list...)
	if err != nil {
		return err
	}
	return nerrors.ThrowNew(r, "", "ERR_UNSUPPORTED_ESM_URL_SCHEME", url, arr)
}

// getSourceSync is getSourceSync(url, context), called with this: getSource read at once, a file
// with readFileSync.
func (l *esmLoad) getSourceSync(this, url js.Value) (out js.Value, err error) {
	const fn = "getSourceSync"
	r := l.m.r
	err = l.f.Method(fn, 58, 11, this, l.getSourceSyncFn, func() error {
		protocol, err := goutil.Destructure(r, url, "protocol", "url")
		if err != nil {
			return err
		}
		l.f.At(fn, 58, 21)
		responseURL, err := url.Get("href")
		if err != nil {
			return err
		}
		var source js.Value
		switch {
		case is(protocol, "file:"):
			l.f.At(fn, 62, 14)
			source, err = r.Call(l.readFileSync, js.Value{}, url)
		case is(protocol, "data:"):
			source, err = l.dataSource(fn, 64, url, responseURL)
		default:
			l.f.At(fn, 71, 11)
			return l.unsupported(url, "file", "data")
		}
		if err != nil {
			return err
		}
		out, err = l.m.object(l.m.null, "responseURL", responseURL, "source", source)
		return err
	})
	return out, err
}

// defaultLoadSync is defaultLoadSync(url, context = kEmptyObject): defaultLoad at once, the source
// it reads put in context.
func (l *esmLoad) defaultLoadSync(c js.FunctionCall) (out js.Value, err error) {
	const fn = "defaultLoadSync"
	r := l.m.r
	url, context := c.Argument(0), c.Argument(1)
	if context.IsUndefined() {
		context = l.m.emptyObject
	}
	err = l.f.Method(fn, 159, 11, c.This, l.defaultLoadSyncFn, func() error {
		responseURL := url
		importAttributes, err := goutil.Destructure(r, context, "importAttributes", "context")
		if err != nil {
			return err
		}
		l.f.At(fn, 161, 5)
		format, err := goutil.Destructure(r, context, "format", "context")
		if err != nil {
			return err
		}
		l.f.At(fn, 162, 5)
		source, err := context.Get("source")
		if err != nil {
			return err
		}
		l.f.At(fn, 165, 23)
		urlInstance, err := r.Construct(l.urlCtor, js.Value{}, url)
		if err != nil {
			return err
		}
		l.f.At(fn, 167, 3)
		if err := l.throwIfUnsupportedURLScheme(urlInstance); err != nil {
			return err
		}
		l.f.At(fn, 169, 19)
		protocol, err := goutil.Get(r, urlInstance, l.m.str("protocol"))
		if err != nil {
			return err
		}
		if is(protocol, "node:") {
			source = l.m.null
		} else if source.IsNullish() {
			l.f.At(fn, 172, 32)
			res, err := l.getSourceSync(js.Value{}, urlInstance)
			if err != nil {
				return err
			}
			l.f.At(fn, 172, 5)
			if responseURL, err = res.Get("responseURL"); err != nil {
				return err
			}
			if source, err = res.Get("source"); err != nil {
				return err
			}
			l.f.At(fn, 173, 20)
			if err := goutil.Set(r, context, l.m.str("source"), source); err != nil {
				return err
			}
		}
		if format.IsNullish() {
			l.f.At(fn, 176, 14)
			if format, err = r.Call(l.getFormat, js.Value{}, urlInstance, context); err != nil {
				return err
			}
		}
		l.f.At(fn, 178, 3)
		if _, err := r.Call(l.validateAttributes, js.Value{}, url, format, importAttributes); err != nil {
			return err
		}
		out, err = l.m.object(l.m.null, "format", format, "responseURL", responseURL, "source", source)
		return err
	})
	return out, err
}

// throwIfUnsupportedURLScheme throws for a URL whose protocol the default loader cannot load from.
func (l *esmLoad) throwIfUnsupportedURLScheme(parsed js.Value) error {
	const fn = "throwIfUnsupportedURLScheme"
	return l.f.In(fn, 196, 28, func() error {
		var protocol js.Value
		if !parsed.IsNullish() {
			var err error
			if protocol, err = parsed.Get("protocol"); err != nil {
				return err
			}
		}
		if !protocol.ToBoolean() {
			return nil
		}
		for _, s := range []string{"file:", "data:", "node:", "https:", "http:"} {
			if is(protocol, s) {
				return nil
			}
		}
		l.f.At(fn, 208, 11)
		return l.unsupported(parsed, "file", "data", "node")
	})
}

// throwUnknownModuleFormat throws ERR_UNKNOWN_MODULE_FORMAT for the falsy format a load returned: a
// data: URL's media type, or the format.
func (l *esmLoad) throwUnknownModuleFormat(c js.FunctionCall) (js.Value, error) {
	const fn = "throwUnknownModuleFormat"
	r := l.m.r
	url, format := c.Argument(0), c.Argument(1)
	return js.Value{}, l.f.Method(fn, 220, 19, c.This, l.throwUnknownFn, func() error {
		match, err := r.Call(l.regExpExec, js.Value{}, l.dataURL, url)
		if err != nil {
			return err
		}
		if match.ToBoolean() {
			l.f.At(fn, 226, 15)
			if format, err = match.GetIndex(1); err != nil {
				return err
			}
		}
		l.f.At(fn, 225, 9)
		return nerrors.ThrowNew(r, "", "ERR_UNKNOWN_MODULE_FORMAT", format, url)
	})
}
