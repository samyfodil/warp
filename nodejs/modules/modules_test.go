package modules_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// check runs a fixture that is handed the internal module id as global, and TMP a fresh directory.
func check(t *testing.T, file, id, global string) {
	nodetest.Check(t, file, func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		m, err := builtin.Require(vm, id)
		if err != nil {
			return err
		}
		return vm.Set(global, m)
	})
}

func TestPackageJSONReader(t *testing.T) {
	check(t, "testdata/package_json_reader.js", "internal/modules/package_json_reader", "packageJsonReader")
}

func TestHelpers(t *testing.T) {
	check(t, "testdata/helpers.js", "internal/modules/helpers", "modulesHelpers")
}

func TestCustomizationHooks(t *testing.T) {
	check(t, "testdata/customization_hooks.js", "internal/modules/customization_hooks", "modulesCustomizationHooks")
}

func TestRegisterHooks(t *testing.T) { nodetest.Check(t, "testdata/register_hooks.js", nil) }

// The leaves of node's ES module loader: shared_constants, formats, assert, initialize_import_meta
// and get_format, handed to the fixture as globals.
//
// Ablate: give every protocol in defaultGetFormat the fast path's switch (protocol object fails:
// one toString, not two).
func TestESMLeaves(t *testing.T) {
	nodetest.Check(t, "testdata/esm_leaves.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		for _, g := range []struct{ global, id string }{
			{"esmSharedConstants", "internal/modules/esm/shared_constants"},
			{"esmFormats", "internal/modules/esm/formats"},
			{"esmAssert", "internal/modules/esm/assert"},
			{"esmInitializeImportMeta", "internal/modules/esm/initialize_import_meta"},
			{"esmGetFormat", "internal/modules/esm/get_format"},
		} {
			m, err := builtin.Require(vm, g.id)
			if err != nil {
				return err
			}
			if err := vm.Set(g.global, m); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestCJSLoader(t *testing.T) { nodetest.CheckProcess(t, "testdata/cjs_loader.js", false) }

// The hooks thread module.register starts (esm/worker): its answers, a never-settled hook, and a
// hook's uncaught exception.
func TestRegisterWorker(t *testing.T) {
	for _, f := range []string{"register_worker", "register_never", "register_uncaught"} {
		t.Run(f, func(t *testing.T) { nodetest.CheckProcess(t, "testdata/"+f+".js", false) })
	}
}

// Module.runMain (run_main's executeUserEntryPoint) on CommonJS and ES module entry points.
//
// Ablate: AwaitAt the callback at 98:6 in runmain.go (the ES module entries' async frame fails).
func TestRunMain(t *testing.T) { nodetest.CheckProcess(t, "testdata/run_main.js", false) }

// The loader's functions node assigns unnamed, called on other receivers than node's; the reads of
// a parent's id node's debug arguments and labels make whether or not they print.
//
// Ablate: name Module.prototype.require "require" in protoRequire (require fails: "Object.require");
// read the id in Module._load only under l.debug.On() (id reads fails: 1).
func TestCJSReceivers(t *testing.T) { nodetest.Check(t, "testdata/cjs_receivers.js", nil) }

func TestTypeScript(t *testing.T) {
	check(t, "testdata/typescript.js", "internal/modules/typescript", "modulesTypescript")
}

// TestTypeScriptWithoutAmaro holds what node's source does without amaro, which no official node
// records: assertTypeScript (node:internal/util:204:11) throws in loadTypeScriptParser's
// initializer, which getLazy calls (internal/util:761:15) and runs again on the next call.
func TestTypeScriptWithoutAmaro(t *testing.T) {
	const noTS = "Error [ERR_NO_TYPESCRIPT]: Node.js is not compiled with TypeScript support | " +
		"assertTypeScript (node:internal/util:204:11) | node:internal/modules/typescript:45:3 | node:internal/util:761:15 | " +
		"parseTypeScript (node:internal/modules/typescript:57:17) | processTypeScriptCode (node:internal/modules/typescript:129:42) | "
	want := strings.Join([]string{
		"amaro undefined",
		"strip " + noTS + "Object.stripTypeScriptTypes (node:internal/modules/typescript:106:10)",
		"strip again " + noTS + "Object.stripTypeScriptTypes (node:internal/modules/typescript:106:10)",
		"module " + noTS + "Object.stripTypeScriptModuleTypes (node:internal/modules/typescript:196:22)",
	}, "\n") + "\n"
	got := nodetest.Run(t, "testdata/typescript_no_amaro.js", func(vm *js.Runtime) error {
		m, err := builtin.Require(vm, "internal/modules/typescript")
		if err != nil {
			return err
		}
		return vm.Set("modulesTypescript", m)
	})
	nodetest.Diff(t, got, want)
}

// module_map's ResolveCache and LoadCache: their classes, keys, entries and errors.
//
// Ablate: drop the brand check in cachedImports (ResolveCache iterable fails: the Map constructor's
// set succeeds).
func TestESMModuleMap(t *testing.T) {
	nodetest.Check(t, "testdata/esm_module_map.js", func(vm *js.Runtime) error {
		for _, g := range []struct{ global, id string }{
			{"esmModuleMap", "internal/modules/esm/module_map"},
			{"esmModuleJob", "internal/modules/esm/module_job"},
		} {
			m, err := builtin.Require(vm, g.id)
			if err != nil {
				return err
			}
			if err := vm.Set(g.global, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// esm/utils: the loader's conditions and module registries, and the callbacks of import() and
// import.meta, through files, builtins, vm scripts and functions.
func TestESMUtils(t *testing.T) {
	check(t, "testdata/esm_utils.js", "internal/modules/esm/utils", "esmUtils")
}

// cjs-module-lexer: the names a CommonJS module offers an importer, and the errors of a source the
// lexer cannot read, in lexer.js's frames, with where it stopped.
//
// Ablate: drop the l.call/l.ret pair around tryParseRequire's stringLiteral (require("abc fails: no
// tryParseRequire frame); make decodeJSString's \8 return ok false (the escapes line fails: no "8").
func TestCJSLexer(t *testing.T) {
	check(t, "testdata/cjs_lexer.js", "internal/deps/cjs-module-lexer/lexer", "cjsLexer")
}

// create_dynamic_module: the wasm translator's facade module, its reflect and ready callbacks, and the
// errors of what it is given, in node's frames.
//
// Ablate: in done, call each ready callback without removing it first (the a,b,c,a order fails: a
// does not run a second time).
func TestESMDynamic(t *testing.T) {
	nodetest.Check(t, "testdata/esm_dynamic.js", func(vm *js.Runtime) error {
		for _, g := range []struct{ global, id string }{
			{"esmDynamic", "internal/modules/esm/create_dynamic_module"},
			{"esmUtils", "internal/modules/esm/utils"},
		} {
			m, err := builtin.Require(vm, g.id)
			if err != nil {
				return err
			}
			if err := vm.Set(g.global, m); err != nil {
				return err
			}
		}
		return nil
	})
}

// esm/load: the default load hook and its sync twin, what they read of the context in which order,
// their ticks, and their errors in node's frames, the async ones through getSource's awaits.
//
// Ablate: drop the AsyncFrame of asyncCall.await (file missing loses its async getSource and
// defaultLoad frames).
func TestESMLoad(t *testing.T) {
	check(t, "testdata/esm_load.js", "internal/modules/esm/load", "esmLoad")
}

// esm/module_job: ModuleJob, ModuleJobSync and ModuleJobBase over real ModuleWraps and a fake
// loader: what they ask the loader in which order, their ticks, the errors they decorate (a
// CommonJS module's missing export, a CommonJS global in ES module scope) and their frames.
func TestESMModuleJob(t *testing.T) {
	nodetest.Check(t, "testdata/esm_module_job.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		m, err := builtin.Require(vm, "internal/modules/esm/module_job")
		if err != nil {
			return err
		}
		if err := vm.Set("esmModuleJob", m); err != nil {
			return err
		}
		b, err := builtin.Binding(vm, "module_wrap")
		if err != nil {
			return err
		}
		return vm.Set("moduleWrapBinding", b)
	})
}

// esm/translators: each translator over real sources, the ModuleWraps it makes evaluated, what it
// leaves in the CommonJS cache, its warnings and its errors in their frames.
func TestESMTranslators(t *testing.T) {
	nodetest.Check(t, "testdata/esm_translators.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		for _, g := range []struct{ global, id string }{
			{"esmTranslators", "internal/modules/esm/translators"},
			{"cjsLoaderInternal", "internal/modules/cjs/loader"},
		} {
			m, err := builtin.Require(vm, g.id)
			if err != nil {
				return err
			}
			if err := vm.Set(g.global, m); err != nil {
				return err
			}
		}
		return nil
	})
}

func TestESMResolve(t *testing.T) {
	nodetest.Check(t, "testdata/esm_resolve.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		m, err := builtin.Require(vm, "internal/modules/esm/resolve")
		if err != nil {
			return err
		}
		return vm.Set("esmResolve", m)
	})
}

func TestESMHooks(t *testing.T) {
	nodetest.Check(t, "testdata/esm_hooks.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		m, err := builtin.Require(vm, "internal/modules/esm/hooks")
		if err != nil {
			return err
		}
		return vm.Set("esmHooks", m)
	})
}

func TestESMLoader(t *testing.T) {
	nodetest.Check(t, "testdata/esm_loader.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		m, err := builtin.Require(vm, "internal/modules/esm/loader")
		if err != nil {
			return err
		}
		return vm.Set("esmLoader", m)
	})
}

// The public module: Module with the loaders' functions and the source map API set on it, in
// node's frames.
func TestPublicModule(t *testing.T) { nodetest.CheckProcess(t, "testdata/public_module.js", false) }

// node's internal/main/run_main_module: the RegExp statics reset before user code, process.argv[1]
// resolved, and the frames down to its Module.runMain call.
func TestRunMainModule(t *testing.T) {
	nodetest.CheckProcess(t, "testdata/run_main_module.js", false)
}
