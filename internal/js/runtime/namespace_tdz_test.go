package runtime

// A Module Namespace's [[Get]] is `? targetEnvRec.GetBindingValue(binding.[[BindingName]], true)`
// (step 12), so reading an export whose binding is still uninitialized throws a ReferenceError — and
// an indirect ExportEntry (`export {x} from "mod"`) is a ResolvedBinding ALIAS, not a property read,
// so materializing one must not observe that throw.

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// runModuleGraph runs mainSrc as an ES module against a fixed specifier->source map, and returns the
// error Run produced (nil on success). The module asserts by throwing, so nil means every check held.
func runModuleGraph(t *testing.T, mainSrc string, deps map[string]string) error {
	t.Helper()
	compileMod := func(name, src string) *bytecode.Artifact {
		t.Helper()
		p, perr := parser.ParseModule(name, src)
		if perr != nil {
			t.Fatalf("parse %s: %v", name, perr)
		}
		a, cerr := compiler.CompileModule(p)
		if cerr != nil {
			t.Fatalf("compile %s: %v", name, cerr)
		}
		return a
	}
	art := compileMod("main.js", mainSrc)
	v := New(mem.New(1<<22, 1<<17))
	if err := v.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.RegisterMainModulePath("main.js")
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) {
		src, ok := deps[spec]
		if !ok {
			if spec == "main.js" || strings.HasSuffix(spec, "/main.js") {
				return art, "main.js", nil
			}
			t.Fatalf("unexpected specifier %q", spec)
		}
		return compileMod(spec, src), spec, nil
	})
	_, err := v.Run()
	return err
}

func TestNamespaceGetUninitializedExportThrows(t *testing.T) {
	// `ns.x` where the export's binding is still in its TDZ (the read runs above the `let`) is a
	// ReferenceError — for a local export, a renamed one, an indirect re-export, and `default`.
	// Ablation: drop the isNamespace/IsMissing arm from readMember and every assert.throws fails.
	const main = `
		import * as ns from "main.js";
		function must(f, what) {
			try { f() } catch (e) { if (e instanceof ReferenceError) return; throw new Error(what + ": wrong error " + e) }
			throw new Error(what + ": no throw");
		}
		must(function(){ ns.local1 }, "local1");
		must(function(){ ns.renamed }, "renamed");
		must(function(){ ns.indirect }, "indirect");
		must(function(){ ns.dflt }, "dflt");
		export let local1 = 23;
		let local2 = 45;
		export { local2 as renamed };
		export { local1 as indirect } from "main.js";
		export { local2 as dflt };
	`
	if err := runModuleGraph(t, main, nil); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestNamespaceGetInitializedExportReads(t *testing.T) {
	// The same reads AFTER initialization must succeed — the TDZ arm must not swallow live bindings,
	// and the alias must stay live (`local1` is read through the namespace after a later write).
	const main = `
		export let local1 = 1;
		export { local1 as indirect } from "main.js";
		import * as ns from "main.js";
		if (ns.local1 !== 1) throw new Error("local1 = " + ns.local1);
		if (ns.indirect !== 1) throw new Error("indirect = " + ns.indirect);
		local1 = 7;
		if (ns.local1 !== 7) throw new Error("live local1 = " + ns.local1);
	`
	if err := runModuleGraph(t, main, nil); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestIndirectExportOfUninitializedBindingDoesNotThrow(t *testing.T) {
	// A module that re-exports a name whose source binding is still uninitialized when the re-exporting
	// module's namespace is built. The re-export is a ResolvedBinding alias, so building it must NOT run
	// [[Get]]. Ablation: emit OpGetProp instead of OpNsRawGet in the namespace trailer — building `dep`'s
	// namespace then throws "Cannot access 'A' before initialization" out of Run.
	const main = `
		import { B, seen } from "dep.js";
		export let A = 5;
		if (seen !== "ReferenceError") throw new Error("seen = " + seen);
		if (B !== 5) throw new Error("B = " + B);
	`
	deps := map[string]string{
		"dep.js": `
			export { A as B } from "main.js";
			export let seen = "none";
			try { A } catch (e) { seen = e.name }
		`,
	}
	if err := runModuleGraph(t, main, deps); err != nil {
		t.Fatalf("run: %v", err)
	}
}

func TestFreezeModuleNamespaceThrows(t *testing.T) {
	// SetIntegrityLevel(frozen) does DefinePropertyOrThrow(O, k, {[[Writable]]: false, …}) per own key,
	// and the namespace exotic [[DefineOwnProperty]] rejects any [[Writable]]: false descriptor — so
	// Object.freeze throws and leaves every export writable. Object.seal passes only
	// {[[Configurable]]: false}, which the exotic accepts, so sealing succeeds.
	// Ablation: remove the isNamespace arm from hostObjectFreeze.
	const main = `
		import * as ns from "main.js";
		export var x = 1;
		var threw = 0;
		try { Object.freeze(ns) } catch (e) { threw = e instanceof TypeError ? 1 : 2 }
		if (threw !== 1) throw new Error("freeze threw " + threw);
		if (Object.isFrozen(ns)) throw new Error("namespace reported frozen");
		if (!Object.getOwnPropertyDescriptor(ns, "x").writable) throw new Error("export lost writable");
		if (Object.seal(ns) !== ns) throw new Error("seal did not return the namespace");
	`
	if err := runModuleGraph(t, main, nil); err != nil {
		t.Fatalf("run: %v", err)
	}
}
