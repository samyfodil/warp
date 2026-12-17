package modules

import (
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

const metaScript = "node:internal/modules/esm/initialize_import_meta"

func init() { register("internal/modules/esm/initialize_import_meta", (*mod).importMetaExports) }

// makeImportMeta makes initializeImportMeta, and the template of the import.meta.resolve functions
// it makes, whose data is [defaultParentURL, loader].
func (e *esmMod) makeImportMeta() error {
	var err error
	if e.resolveT, err = e.m.r.NewConstructorTemplate("resolve", 1, e.resolveCall); err != nil {
		return err
	}
	return e.function(&e.importMetaFn, "initializeImportMeta", 3, func(c js.FunctionCall) (out js.Value, err error) {
		err = e.metaF.Method("initializeImportMeta", 57, 11, c.This, e.importMetaFn, func() (err error) {
			out, err = e.initializeImportMeta(c.Argument(0), c.Argument(1), c.Argument(2))
			return err
		})
		return out, err
	})
}

func (m *mod) importMetaExports() (js.Value, error) {
	e, err := m.esmOf()
	if err != nil {
		return js.Value{}, err
	}
	return e.m.object(js.Value{}, "initializeImportMeta", e.importMetaFn)
}

// initializeImportMeta is node's initializeImportMeta(meta, context, loader): meta given a file's
// dirname and filename, resolve when the loader allows it, and url.
func (e *esmMod) initializeImportMeta(meta, context, loader js.Value) (js.Value, error) {
	const fn = "initializeImportMeta"
	r, f := e.m.r, e.metaF
	url, err := goutil.Destructure(r, context, "url", "context")
	if err != nil {
		return js.Value{}, err
	}
	var file bool
	if url.IsString() {
		file = strings.HasPrefix(url.String(), "file:")
	} else {
		f.At(fn, 60, 7)
		starts, err := r.Call(e.startsWith, js.Value{}, url, e.m.str("file:"))
		if err != nil {
			return js.Value{}, err
		}
		file = starts.StrictEquals(r.Bool(true))
	}
	if file {
		f.At(fn, 63, 22)
		path, err := r.Call(e.fileURLToPath, js.Value{}, url)
		if err != nil {
			return js.Value{}, err
		}
		f.At(fn, 64, 18)
		if err := goutil.Set(r, meta, e.m.str("dirname"), e.m.str(e.m.path.Dirname(path.String()))); err != nil {
			return js.Value{}, err
		}
		f.At(fn, 65, 19)
		if err := goutil.Set(r, meta, e.m.str("filename"), path); err != nil {
			return js.Value{}, err
		}
	}
	allow := !loader.ToBoolean()
	if !allow {
		f.At(fn, 68, 25)
		v, err := loader.Get("allowImportMetaResolve")
		if err != nil {
			return js.Value{}, err
		}
		allow = v.ToBoolean()
	}
	if allow {
		data, err := r.NewArray(url, loader)
		if err != nil {
			return js.Value{}, err
		}
		resolve, err := e.resolveT.New(data)
		if err != nil {
			return js.Value{}, err
		}
		f.At(fn, 69, 18)
		if err := goutil.Set(r, meta, e.m.str("resolve"), resolve); err != nil {
			return js.Value{}, err
		}
	}
	f.At(fn, 72, 12)
	if err := goutil.Set(r, meta, e.m.str("url"), url); err != nil {
		return js.Value{}, err
	}
	return meta, nil
}

// resolveCall is import.meta.resolve(specifier, parentURL = defaultParentURL), the function
// createImportMetaResolve(defaultParentURL, loader, allowParentURL) returns: the URL the loader
// resolves specifier to, or the one its not-found error names.
func (e *esmMod) resolveCall(c js.FunctionCall) (js.Value, error) {
	const fn = "resolve"
	f := e.metaF
	defaultParentURL, err := c.Data.GetIndex(0)
	if err != nil {
		return js.Value{}, err
	}
	loader, err := c.Data.GetIndex(1)
	if err != nil {
		return js.Value{}, err
	}
	specifier, parentURL := c.Argument(0), c.Argument(1)
	if parentURL.IsUndefined() || !e.metaResolve {
		parentURL = defaultParentURL
	}
	var out js.Value
	err = f.Method(fn, 33, 25, c.This, js.Value{}, func() error {
		url, err := e.resolveSync(loader, specifier, parentURL)
		if err == nil {
			out = url
			return nil
		}
		thrown, ok := thrown(err)
		if !ok || thrown.IsNullish() {
			return err
		}
		f.At(fn, 36, 22)
		code, cerr := thrown.Get("code")
		if cerr != nil {
			return cerr
		}
		if !code.IsString() || (code.String() != "ERR_UNSUPPORTED_DIR_IMPORT" && code.String() != "ERR_MODULE_NOT_FOUND") {
			return err
		}
		f.At(fn, 39, 14)
		url, uerr := thrown.Get("url")
		if uerr != nil {
			return uerr
		}
		if !url.ToBoolean() {
			return err
		}
		out = url
		return nil
	})
	return out, err
}

// resolveSync is resolve's ({ url } = loader.resolveSync(specifier, parentURL)).
func (e *esmMod) resolveSync(loader, specifier, parentURL js.Value) (js.Value, error) {
	r := e.m.r
	method, err := goutil.Get(r, loader, e.m.str("resolveSync"))
	if err != nil {
		return js.Value{}, err
	}
	if !method.IsFunction() {
		return js.Value{}, r.ThrowTypeError("loader.resolveSync is not a function")
	}
	res, err := r.Call(method, loader, specifier, parentURL)
	if err != nil {
		return js.Value{}, err
	}
	e.metaF.At("resolve", 33, 10)
	return goutil.Destructure(r, res, "url", "loader.resolveSync(...)")
}
