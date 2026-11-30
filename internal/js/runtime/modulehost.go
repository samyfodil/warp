package runtime

// Host entry points into the module loader, for an embedder that runs ES modules from Go (the public
// facade, github.com/samyfodil/warp/engine). Each is a Go-side name for a step the loader already takes for JS code:
// ImportModule is EvaluateImportCall's load-and-evaluate with the referrer the host names, and
// EvaluateModule is the synchronous resolve-link-evaluate a static import performs, rooted as a dynamic
// import is (the static link check runs first).

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// SetImportMetaHook installs the host's HostGetImportMetaProperties / HostFinalizeImportMeta: fn runs
// once per module, when its import.meta object is created, with the module's resolved path (what the
// import resolver returned for it) and the object, which fn may populate. A returned *ThrownError
// throws from the `import.meta` expression. nil removes it.
func (vm *VM) SetImportMetaHook(fn func(path string, meta value.Value) error) {
	vm.importMetaHook = fn
}

// SetSyntheticModuleHook installs the evaluation of the host's Synthetic Module Records: modules
// whose artifact the host made only to lay out their exported bindings. fn sees every module once its
// <main> has run, before its namespace is built, and evaluates the ones whose artifact it made: set
// stores v in the module's top-level binding local. A returned *ThrownError is the module's
// evaluation error; any other error is an engine fault.
func (vm *VM) SetSyntheticModuleHook(fn func(art *bytecode.Artifact, path string, set func(local string, v value.Value) error) error) {
	vm.syntheticHook = fn
}

// ImportModule is import(specifier) issued by the host on behalf of referrer (a resolved module path,
// a script name, or "" for none): a promise for the module's namespace. As for import(), the load runs
// from the job queue, so nothing is resolved or evaluated until the host drains it, and every failure
// rejects the promise. A returned error is an engine fault.
func (vm *VM) ImportModule(referrer, specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
	prom, promCell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.deferModuleLoad(promCell, referrer, specifier, attrs, vm.loadModuleInto); err != nil {
		return value.Undefined, err
	}
	return prom, nil
}

// EvaluateModule resolves specifier against referrer, links the graph and evaluates it synchronously,
// returning the module's namespace. A graph with top-level await is not waited for: the result is then
// the module's evaluation promise (a host that must refuse such a graph walks it first). A module
// already evaluated returns its namespace; one mid-evaluation returns its live namespace. A
// JS-observable failure is a *ThrownError.
func (vm *VM) EvaluateModule(referrer, specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
	return vm.resolveModule(referrer, specifier, true, attrs)
}

// ModuleState is where a loaded module is in its lifecycle, as the host sees it.
type ModuleState uint8

const (
	ModuleAbsent     ModuleState = iota // never loaded into this VM
	ModuleLinked                        // loaded (a deferred import), body not run
	ModuleEvaluating                    // its body is running: a cycle leads back to it
	ModuleEvaluated                     // its body ran (for a top-level-await module: started)
	ModuleErrored                       // its body threw; every import re-throws the same value
)

// ModuleStateOf reports the state of the module whose resolved path is path.
func (vm *VM) ModuleStateOf(path string) ModuleState {
	mid, ok := vm.moduleByPath[path]
	if !ok {
		return ModuleAbsent
	}
	switch vm.modules[mid].status {
	case modEvaluating:
		return ModuleEvaluating
	case modEvaluated:
		return ModuleEvaluated
	case modErrored:
		return ModuleErrored
	}
	return ModuleLinked
}
