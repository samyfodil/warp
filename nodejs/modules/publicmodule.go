package modules

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// module, the public module: Module with the loaders' functions and the source map API set on it, in
// node's order and frames (lib/module.js).
func init() { builtin.RegisterInternal("module", loadPublicModule) }

func loadPublicModule(r *js.Runtime, module js.Value) error {
	l := goutil.NewLib(r)
	var findSourceMap, getSupport, setSupport, Module, register, SourceMap js.Value
	var constants, enableCache, flushCache, cacheDir, findPackageJSON, stripTypes js.Value
	const cache, helpers = "internal/source_map/source_map_cache", "internal/modules/helpers"
	if err := builtin.Take(r, l,
		builtin.Imp(cache, &findSourceMap, "findSourceMap"),
		builtin.Imp(cache, &getSupport, "getSourceMapsSupport"),
		builtin.Imp(cache, &setSupport, "setSourceMapsSupport"),
		builtin.Imp("internal/modules/cjs/loader", &Module, "Module"),
		builtin.Imp("internal/modules/esm/loader", &register, "register"),
		builtin.Imp("internal/source_map/source_map", &SourceMap, "SourceMap"),
		builtin.Imp(helpers, &constants, "constants"),
		builtin.Imp(helpers, &enableCache, "enableCompileCache"),
		builtin.Imp(helpers, &flushCache, "flushCompileCache"),
		builtin.Imp(helpers, &cacheDir, "getCompileCacheDir"),
		builtin.Imp("internal/modules/package_json_reader", &findPackageJSON, "findPackageJSON"),
		builtin.Imp("internal/modules/typescript", &stripTypes, "stripTypeScriptTypes"),
	); err != nil {
		return err
	}
	sets := []struct {
		line, col int
		key       string
		v         js.Value
	}{
		{24, 17, "register", register},
		{25, 18, "constants", constants},
		{26, 27, "enableCompileCache", enableCache},
		{27, 24, "findPackageJSON", findPackageJSON},
		{28, 26, "flushCompileCache", flushCache},
		{29, 27, "getCompileCacheDir", cacheDir},
		{30, 29, "stripTypeScriptTypes", stripTypes},
		{33, 22, "findSourceMap", findSourceMap},
		{34, 18, "SourceMap", SourceMap},
		{35, 29, "getSourceMapsSupport", getSupport},
		{36, 29, "setSourceMapsSupport", setSupport},
	}
	_, err := l.In(goutil.NewFrames(r, "node:module"), "", 24, 17, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		for _, s := range sets {
			x.Set(s.line, s.col, Module, s.key, s.v)
		}
		return js.Value{}
	})
	if err != nil {
		return err
	}
	return module.Set("exports", Module)
}
