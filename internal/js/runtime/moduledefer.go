package runtime

// The DEFER phase of a ModuleRequest — `import defer * as ns from "m"` and `import.defer("m")`.
//
// A deferred import LOADS and LINKS the module's whole requested graph but evaluates nothing; the
// module body runs, synchronously, at the first access to a property of the deferred namespace. So
// the two halves here are:
//
//	loadModuleGraph   HostLoadImportedModule + LoadRequestedModules with no Evaluate: it registers
//	                  each module at status modLinked and walks its [[RequestedModules]], so a host
//	                  resolution failure or a parse error ANYWHERE in the graph still throws eagerly,
//	                  at the import — exactly where the eager phase would have thrown it.
//	deferredNamespace the [[DeferredNamespace]] exotic. It is a Module Namespace with the
//	                  ObjDeferredNamespace bit and NO export entries — only a @@toStringTag "Deferred
//	                  Module" — so every namespace MOP operation that would have to consult the export
//	                  list must first call ensureDeferredEvaluation. The exceptions are the spec's
//	                  "symbol-like" keys (IsSymbolLikeNamespaceKey): any Symbol, plus the string
//	                  "then", which read the object's real own slots instead. That "then" rule is what
//	                  lets a promise resolve WITH a deferred namespace without evaluating it.
//
// Evaluation itself is EnsureDeferredNamespaceEvaluation: a module already evaluated is a no-op, one
// whose body threw re-throws the SAME [[EvaluationError]] value, and one that cannot run to
// completion synchronously — it is mid-evaluation (a cycle back into an ancestor), or its graph
// contains a top-level await — is a TypeError, per ReadyForSyncExecution.

import (
	"errors"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// hostLoadModule is HostLoadImportedModule's resolve step: hand (referrer, specifier) to the host
// resolver and turn a failure into the *ThrownError the importing code sees — a SyntaxError when the
// host parsed the module and rejected it, the host's TypeError otherwise. It loads only; nothing is
// registered, linked or evaluated.
func (vm *VM) hostLoadModule(referrer, specifier string, attrs bytecode.ImportAttrs) (*bytecode.Artifact, string, error) {
	art, resolved, rerr := vm.loadImport(referrer, specifier, attrs)
	if errors.Is(rerr, errNoResolver) {
		return nil, "", vm.makeThrow("TypeError", "dynamic import is not supported in this host")
	}
	if rerr != nil {
		var te *ThrownError
		if errors.As(rerr, &te) {
			return nil, "", te // the host built the error itself (node's ERR_MODULE_NOT_FOUND, say)
		}
		if errors.Is(rerr, ErrModuleSyntax) {
			_, terr := vm.throwCompileError(rerr, 0, 0)
			return nil, "", terr
		}
		return nil, "", vm.makeThrow("TypeError", rerr.Error())
	}
	return art, resolved, nil
}

// currentReferrer is the resolved path of the running module — the referrer a nested import resolves
// against. "" for the main program and eval units.
func (vm *VM) currentReferrer() string {
	if vm.curMid < len(vm.modules) {
		return vm.modules[vm.curMid].path
	}
	return ""
}

// currentRequestAttrs looks up the CURRENTLY RUNNING module's own static import attributes for
// specifier (ModuleRecord.RequestAttrs, recorded from its `with {...}` clause). A static request's
// attrs are compile-time-known, so no bytecode operand is needed; a dynamic import()'s attrs are a
// runtime value threaded explicitly (see evaluateImportCall/applyImportOptions).
func (vm *VM) currentRequestAttrs(specifier string) bytecode.ImportAttrs {
	if vm.curMid >= len(vm.modules) {
		return nil
	}
	mr := vm.modules[vm.curMid].art.ModuleRecord
	if mr == nil {
		return nil
	}
	return mr.RequestAttrs[specifier]
}

// registerLoadedModule builds the runtime state for a freshly resolved artifact and puts it in the
// module table at status modLinked: loaded and linkable, body not run. Shared by the eager path
// (which evaluates immediately afterwards) and the defer phase (which does not).
//
// registerLoadedModule registers an imported module, an added unit like an eval'd one, under its
// resolved path, with its own scope object; the native fn table grows to cover its functions.
func (vm *VM) registerLoadedModule(art *bytecode.Artifact, resolved string) (int, error) {
	scope, serr := vm.newObject()
	if serr != nil {
		return 0, serr
	}
	// A module's scope object is a scope object: boxed properties (shared slots), so import
	// aliasing sees stable box refs.
	vm.writeU32(scope.Ref(), value.ObjFlagsOff, vm.readU32(scope.Ref(), value.ObjFlagsOff)|value.ObjBoxedProps)
	m, berr := vm.buildModule(art, scope.Ref(), false) // module vars non-configurable
	if berr != nil {
		return 0, berr
	}
	m.path = resolved
	m.status = modLinked
	m.realm, m.realmKnown = vm.realmID, true
	mid := vm.registerModule(m)
	vm.moduleByPath[resolved] = mid
	if err := vm.installNativeTable(); err != nil {
		return 0, err
	}
	return mid, nil
}

// loadModuleGraph is LoadRequestedModules for the defer phase: resolve specifier, register the module
// unevaluated, then recursively load every specifier it requests. A module already in the table is
// returned as it stands (its own graph was loaded, or it is already running/evaluated), which also
// breaks import cycles — the module is in moduleByPath before its dependencies are walked.
//
// Nothing here evaluates, but everything here can still THROW: a missing module or an unparseable one
// is reported at the deferred import, not at the first property access, because Load precedes the
// deferral. Returns the module id.
func (vm *VM) loadModuleGraph(referrer, specifier string, attrs bytecode.ImportAttrs) (int, error) {
	art, resolved, err := vm.hostLoadModule(referrer, specifier, attrs)
	if err != nil {
		return 0, err
	}
	if mid, ok := vm.moduleByPath[resolved]; ok {
		return mid, nil
	}
	mid, rerr := vm.registerLoadedModule(art, resolved)
	if rerr != nil {
		return 0, rerr
	}
	if art.ModuleRecord == nil {
		return mid, nil
	}
	deps := make(map[string]int, len(art.ModuleRecord.Requested))
	vm.modules[mid].deps = deps
	for _, spec := range art.ModuleRecord.Requested {
		dep, derr := vm.loadModuleGraph(resolved, spec, art.ModuleRecord.RequestAttrs[spec])
		if derr != nil {
			return 0, derr
		}
		deps[spec] = dep
	}
	return mid, nil
}

// deferredNamespace is GetModuleNamespace(module, ~defer~): the module's cached [[DeferredNamespace]],
// created on first request. It is a Module Namespace exotic — null prototype, non-extensible, [[Set]]
// and [[DefineOwnProperty]] always fail — carrying ObjDeferredNamespace and, as its ONLY own property,
// a @@toStringTag of "Deferred Module" (not "Module": the tag is how the two namespaces are told apart
// without evaluating). Its export entries appear only when the module is evaluated.
func (vm *VM) deferredNamespace(mid int) (value.Value, error) {
	m := vm.modules[mid]
	if m.deferredNs.IsObjectLike() {
		return m.deferredNs, nil
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	ref := obj.Ref()
	vm.writeU32(ref, value.ObjProtoOff, 0) // [[GetPrototypeOf]] is null
	vm.shapeDemote(ref)
	// Export entries alias the defining module's binding boxes (appendPropBox), so the object is a
	// boxed-props object from birth — the flag has to be set before anything is appended.
	vm.writeU32(ref, value.ObjFlagsOff, vm.readU32(ref, value.ObjFlagsOff)|
		value.ObjBoxedProps|value.ObjModuleNamespace|value.ObjDeferredNamespace|value.ObjNonExtensible)
	if terr := vm.appendDeferredTag(ref); terr != nil {
		return value.Undefined, terr
	}
	m.deferredNs = obj
	vm.anyDeferredNs = true
	return obj, nil
}

// appendDeferredTag appends the @@toStringTag "Deferred Module" data property {!w,!e,!c}. It is
// appended LAST, both at birth and after the export entries are filled in, because
// [[OwnPropertyKeys]] reports the exports first and the symbol keys after them.
func (vm *VM) appendDeferredTag(nsRef uint32) error {
	if vm.symToStringTag == 0 {
		return nil
	}
	tag, err := vm.AllocString("Deferred Module")
	if err != nil {
		return err
	}
	return vm.appendProp(nsRef, vm.symToStringTag, tag, 0)
}

// isDeferredNamespace reports whether objRef carries the [[Deferred]] slot.
func (vm *VM) isDeferredNamespace(objRef uint32) bool {
	return vm.anyDeferredNs && vm.readU32(objRef, value.ObjFlagsOff)&value.ObjDeferredNamespace != 0
}

// symbolLikeNamespaceKey is IsSymbolLikeNamespaceKey(P, O) for a key on a DEFERRED namespace: every
// Symbol, plus the string "then". Those keys never consult the export list, so they never trigger
// evaluation — the "then" case is what keeps a deferred namespace from looking thenable to
// Promise.resolve, which would otherwise evaluate the module just to hand it to an await.
func (vm *VM) symbolLikeNamespaceKey(keyRef uint32) bool {
	return vm.isSymbolKey(keyRef) || vm.mem.ReadString(keyRef) == "then"
}

// deferredTouch is the guard every namespace MOP operation that consults the export list runs first:
// GetModuleExportsList's "if [[Deferred]], evaluate" step. A no-op unless objRef is a deferred
// namespace and keyRef is a real (non-symbol-like) export key. keyRef 0 means "no key" — the
// whole-object operations ([[OwnPropertyKeys]], for-in enumeration), which always trigger.
func (vm *VM) deferredTouch(objRef, keyRef uint32) error {
	if !vm.isDeferredNamespace(objRef) {
		return nil
	}
	if keyRef != 0 && vm.symbolLikeNamespaceKey(keyRef) {
		return nil
	}
	return vm.ensureDeferredEvaluation(objRef)
}

// ensureDeferredEvaluation is EnsureDeferredNamespaceEvaluation(O): evaluate the module behind the
// deferred namespace objRef, exactly once. An already-evaluated module is a no-op; one whose body
// threw re-throws the same [[EvaluationError]]; one that ReadyForSyncExecution rejects — it is
// mid-evaluation, or its graph has a top-level await — is a TypeError, because there is no way to
// finish it synchronously at this access point.
func (vm *VM) ensureDeferredEvaluation(objRef uint32) error {
	mid, ok := vm.deferredModuleOf(objRef)
	if !ok {
		return nil
	}
	m := vm.modules[mid]
	if m.status == modErrored {
		return &ThrownError{Value: m.evalError}
	}
	if m.status == modEvaluated {
		if m.deferredFilled {
			return nil
		}
		switch st, reason := vm.asyncModuleState(mid); st {
		case asyncPending:
			return vm.notReadyForSyncExecution(mid) // ~evaluating-async~: still awaiting
		case asyncRejected:
			return &ThrownError{Value: reason} // its top-level await rejected: the [[EvaluationError]]
		}
		return vm.fillDeferredNamespace(mid)
	}
	if !vm.readyForSyncExecution(mid, map[int]bool{}) {
		return vm.notReadyForSyncExecution(mid)
	}
	if _, err := vm.evaluateModuleBody(mid); err != nil {
		return err
	}
	return vm.fillDeferredNamespace(mid)
}

func (vm *VM) notReadyForSyncExecution(mid int) error {
	return vm.makeThrow("TypeError",
		"module '"+vm.modules[mid].path+"' cannot be evaluated synchronously by a deferred import")
}

// moduleAsyncState distinguishes the two module statuses this engine's `status` field cannot: a
// top-level-await module flips to modEvaluated the moment its body STARTS, because startAsyncMain
// returns at the first await. Its EVALUATION PROMISE is what carries the rest.
type moduleAsyncState uint8

const (
	asyncSettled  moduleAsyncState = iota // ~evaluated~ (or a module with no top-level await at all)
	asyncPending                          // ~evaluating-async~: the body is suspended at an await
	asyncRejected                         // ~evaluated~, with an [[EvaluationError]] to re-throw
)

// asyncModuleState reports a module's real completion state, plus the rejection reason when it has
// one. A module with no evaluation promise is synchronous, and its status already told the whole story.
func (vm *VM) asyncModuleState(mid int) (moduleAsyncState, value.Value) {
	m := vm.modules[mid]
	if !m.evalPromise.IsObjectLike() {
		return asyncSettled, value.Undefined
	}
	cell := vm.promiseCellOf(m.evalPromise)
	if cell == 0 {
		return asyncSettled, value.Undefined
	}
	switch vm.readU32(cell, value.PromStateOff) {
	case value.PromiseFulfilled:
		return asyncSettled, value.Undefined
	case value.PromiseRejected:
		return asyncRejected, vm.readCellValue(cell, value.PromResultOff)
	default:
		return asyncPending, value.Undefined
	}
}

// gatherAsyncTransitiveDependencies is GatherAsynchronousTransitiveDependencies(module): the modules
// under mid that a deferred import CANNOT defer, because they contain a top-level await and so could
// never be run to completion later at a synchronous property access. The walk stops at each such
// module (its own dependencies are its problem, and they evaluate with it) and at anything already
// evaluating or evaluated.
func (vm *VM) gatherAsyncTransitiveDependencies(mid int, seen map[int]bool, out []int) []int {
	if seen[mid] {
		return out
	}
	seen[mid] = true
	m := vm.modules[mid]
	if m.status != modLinked { // ~evaluating~ / ~evaluated~: nothing left to schedule
		return out
	}
	if m.art.Funcs[0].IsAsync { // [[HasTLA]]
		return append(out, mid)
	}
	for _, dep := range moduleDeps(m) {
		out = vm.gatherAsyncTransitiveDependencies(dep, seen, out)
	}
	return out
}

// moduleDeps is GetImportedModule over a module's [[RequestedModules]], in source order — the order
// its async dependencies evaluate in is observable, and module.deps is a map. Only loadModuleGraph
// fills deps, which is exactly the set of modules that can still be at status modLinked; an absent
// specifier is skipped rather than read as module 0.
func moduleDeps(m *module) []int {
	if m.art.ModuleRecord == nil {
		return nil
	}
	out := make([]int, 0, len(m.art.ModuleRecord.Requested))
	for _, spec := range m.art.ModuleRecord.Requested {
		if dep, ok := m.deps[spec]; ok {
			out = append(out, dep)
		}
	}
	return out
}

// startAsyncDependencies STARTS the modules gatherAsyncTransitiveDependencies found, in order, and
// returns them. It deliberately does not wait for any of them: InnerModuleEvaluation splices these
// modules into the IMPORTING module's evaluationList at the deferred request's position, and an entry
// that suspends past its first `await` does NOT hold up the next entry; it becomes one of the
// importing module's [[PendingAsyncDependencies]], joined once after the whole list (step 14).
// Blocking here would run a suspended entry's continuation ahead of every later import in the same
// prologue (flattening-order/main.js).
//
// A STATIC `import defer` hands the started modules to the importing module's own dep-await loop
// (adoptAsyncDependencies); a DYNAMIC `import.defer()` has none and joins them itself
// (joinAsyncDependencies).
func (vm *VM) startAsyncDependencies(mid int) ([]int, error) {
	deps := vm.gatherAsyncTransitiveDependencies(mid, map[int]bool{}, nil)
	for _, dep := range deps {
		if _, err := vm.evaluateModuleBody(dep); err != nil {
			return nil, err
		}
	}
	return deps, nil
}

// adoptAsyncDependencies records deps as extra pending async dependencies of the CURRENTLY RUNNING
// module, so its own dep-await loop (OpModuleDepPending) awaits them alongside its directly requested
// ones. This is the spec's step 14 for a spliced-in module: it is a [[RequestedModules]] entry of the
// deferred module, but an [[AsyncParentModules]] edge to the module that wrote `import defer`.
func (vm *VM) adoptAsyncDependencies(deps []int) {
	if len(deps) == 0 || vm.curMid >= len(vm.modules) {
		return
	}
	m := vm.modules[vm.curMid]
	for _, dep := range deps {
		if dep == vm.curMid {
			continue // awaiting one's own evaluation is a deadlock; moduleDepPending skips it too
		}
		if !slices.Contains(m.deferAsync, dep) {
			m.deferAsync = append(m.deferAsync, dep)
		}
	}
}

// joinAsyncDependencies blocks until each of deps has settled, and re-throws the first rejection. The
// spec joins with SafePerformPromiseAll, not Promise.all, so a patched Promise.prototype.then cannot
// intercept it; nothing here consults a JS-visible "then" either. Only the interleaving is
// approximated: this engine drives an async dependency by draining the microtask queue. Only the
// dynamic `import.defer()` path uses it.
func (vm *VM) joinAsyncDependencies(deps []int) error {
	cells := make([]uint32, 0, len(deps))
	for _, dep := range deps {
		if cell := vm.promiseCellOf(vm.modules[dep].evalPromise); cell != 0 {
			cells = append(cells, cell)
		}
	}
	if len(cells) == 0 {
		return nil
	}
	if derr := vm.drainMicrotasks(); derr != nil {
		return derr
	}
	for _, cell := range cells {
		if vm.readU32(cell, value.PromStateOff) == value.PromiseRejected {
			return &ThrownError{Value: vm.readCellValue(cell, value.PromResultOff)}
		}
	}
	return nil
}

// deferredModuleOf finds the module whose [[DeferredNamespace]] is objRef. A linear scan of the
// module table is right for the cost: it runs only on an operation against a deferred namespace, and
// the table holds one entry per distinct loaded module.
func (vm *VM) deferredModuleOf(objRef uint32) (int, bool) {
	for mid, m := range vm.modules {
		if m.deferredNs.IsObjectLike() && m.deferredNs.Ref() == objRef {
			return mid, true
		}
	}
	return 0, false
}

// readyForSyncExecution is ReadyForSyncExecution(module, seen): can this module's graph be evaluated
// to completion right now, without yielding? No, if any module in it is mid-evaluation (an access
// that cycles back into a module already on the stack) or has a top-level await. An already-evaluated
// module — including one that threw, whose [[Status]] is also ~evaluated~ — stops the walk.
//
// The walk uses module.deps, which loadModuleGraph populated for exactly the modules that can be at
// status modLinked. Any module the walk reaches by another route is already evaluating or evaluated,
// which answers before the dependency walk is needed.
func (vm *VM) readyForSyncExecution(mid int, seen map[int]bool) bool {
	if seen[mid] {
		return true
	}
	seen[mid] = true
	m := vm.modules[mid]
	switch m.status {
	case modEvaluated, modErrored:
		// A top-level-await module reads as modEvaluated from the moment its body starts, so its real
		// state has to come off the evaluation promise: still pending is ~evaluating-async~, and a graph
		// containing one cannot be run to completion synchronously.
		st, _ := vm.asyncModuleState(mid)
		return st != asyncPending
	case modLinked:
	default:
		return false // ~evaluating~: it is on the stack below this access
	}
	if m.art.Funcs[0].IsAsync { // [[HasTLA]]
		return false
	}
	for _, dep := range moduleDeps(m) {
		if !vm.readyForSyncExecution(dep, seen) {
			return false
		}
	}
	return true
}

// fillDeferredNamespace publishes the just-evaluated module's exports onto its deferred namespace.
// The export set and the live binding boxes come from the module's ORDINARY namespace, so the two
// objects expose the very same bindings — they differ only in identity, in the @@toStringTag, and in
// that this one had to be evaluated to get here.
//
// "then" is deliberately NOT published: on a deferred namespace it is a symbol-like key, whose
// [[Get]] / [[GetOwnProperty]] / [[HasProperty]] / [[Delete]] are the ORDINARY operations over the
// object's real own slots — where a module export never appears. (The one place the spec still counts
// it is [[OwnPropertyKeys]], which lists the export names verbatim; a "then" export is missing from
// that list here.)
func (vm *VM) fillDeferredNamespace(mid int) error {
	nsv, err := vm.buildModuleNamespace(mid)
	if err != nil {
		return err
	}
	if !nsv.IsObjectLike() {
		return nil
	}
	dst := vm.modules[mid].deferredNs
	if !dst.IsObjectLike() {
		return nil
	}
	dstRef := dst.Ref()
	// Rebuild the entry chain from scratch: the @@toStringTag written at birth has to move behind the
	// exports. Dropping the property index with the entries matters — ownEntry treats a present index
	// as authoritative, and the re-append would double-insert into a stale one.
	vm.writeU32(dstRef, value.ObjCountOff, 0)
	vm.heap.ForgetNames(dstRef)
	vm.shapeDemote(dstRef)
	vm.heap.SetHashRef(dstRef, 0)
	then, ferr := vm.internPropKey("then")
	if ferr != nil {
		return ferr
	}
	vm.forEachEntry(nsv.Ref(), func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.isSymbolKey(nameRef) || nameRef == then { // an interned key is the text's one ref
			return true
		}
		flags := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if shared := vm.entryRaw(cellRef, eOff); shared.IsBox() && shared.Ref() != 0 {
			ferr = vm.appendPropBox(dstRef, nameRef, shared.Ref(), flags) // the exporter's live binding box
		} else {
			ferr = vm.appendProp(dstRef, nameRef, vm.entryValue(cellRef, eOff), flags)
		}
		return ferr == nil
	})
	if ferr != nil {
		return ferr
	}
	vm.modules[mid].deferredFilled = true
	return vm.appendDeferredTag(dstRef)
}

// evaluateModuleBody runs a LOADED module's body and records the outcome — the Evaluate() half of
// resolveModule, split out so the defer phase can run it later, from the property access that first
// touches the module's deferred namespace. A top-level-await module evaluates asynchronously and its
// evaluation promise becomes the cached result; a synchronous one caches its namespace, or its
// [[EvaluationError]] if the body threw (so every later import re-throws that same value instead of
// re-running the body or handing back a half-built namespace).
func (vm *VM) evaluateModuleBody(mid int) (value.Value, error) {
	m := vm.modules[mid]
	// Leave ~linked~ FIRST, whichever arm runs: a module that imports itself (directly or through a
	// cycle) re-enters resolveModule while its body is running, and only a non-linked status sends that
	// re-entry down the mid-evaluation branch instead of starting the body a second time.
	m.status = modEvaluating
	vm.perfBasicUnit(mid)
	if m.art.Funcs[0].IsAsync {
		// A top-level-await module: its evaluation PROMISE (which fulfills with the namespace) becomes the
		// cached "namespace" — a dynamic import()'s promise adopts it, so the import settles only once the
		// dependency's top-level awaits have all settled.
		evalProm, eerr := vm.evaluateModuleAsync(mid)
		if eerr != nil {
			return value.Undefined, eerr
		}
		m.evalPromise = evalProm
		m.status = modEvaluated
		return evalProm, nil
	}
	if suspendableModuleMain(m.art) {
		return vm.evaluateModuleMaybeAsync(mid)
	}
	ns, xerr := vm.runModuleMain(mid)
	if xerr != nil {
		var te *ThrownError
		if errors.As(xerr, &te) {
			m.evalError = te.Value
			m.status = modErrored
		}
		return value.Undefined, xerr // *ThrownError or engine fault
	}
	m.namespace = ns
	m.status = modEvaluated
	return ns, nil
}

// evaluateModuleMaybeAsync evaluates a module whose <main> parks at OpGenStart because it REQUESTS
// dependencies (suspendableModuleMain) but has no top-level await of its own. It rides
// evaluateModuleAsync's machinery, and the real completion mode is read off the returned promise's
// state, which the compile-time IsAsync flag cannot know:
//
//	fulfilled  the body ran to the end inside the same advanceAsync call: a synchronous completion
//	           (namespace result, no evaluation promise stored). The common case.
//	rejected   the prologue or body threw without ever suspending; surface it as the synchronous
//	           *ThrownError + modErrored.
//	pending    a dependency is still parked past a top-level await: the module is now a real
//	           suspended continuation, and its evaluation promise is adopted by importers like a
//	           TLA module's.
func (vm *VM) evaluateModuleMaybeAsync(mid int) (value.Value, error) {
	m := vm.modules[mid]
	prom, err := vm.evaluateModuleAsync(mid)
	if err != nil {
		return value.Undefined, err // engine fault
	}
	cell := vm.promiseCellOf(prom)
	switch vm.readU32(cell, value.PromStateOff) {
	case value.PromiseFulfilled:
		// Like runModuleMain: the promise fulfilled with the <main>'s value-snapshot namespace; a
		// record-bearing module (always true here) upgrades to the live namespace over the published
		// binding boxes.
		ns, nerr := vm.buildModuleNamespace(mid)
		if nerr != nil {
			return value.Undefined, nerr
		}
		m.namespace = ns
		m.status = modEvaluated
		return ns, nil
	case value.PromiseRejected:
		reason := vm.readCellValue(cell, value.PromResultOff)
		m.evalError = reason
		m.status = modErrored
		return value.Undefined, &ThrownError{Value: reason}
	default: // pending: suspended on a dependency
		m.evalPromise = prom
		m.status = modEvaluated
		return prom, nil
	}
}

// opRequireModuleDefer is OpRequireModule's phase-2 arm and the runtime of `import defer * as ns from
// "m"`: load and link the requested graph, then bind the module's deferred namespace. Nothing is
// evaluated, so the declaration is observably free until the binding is touched.
func (vm *VM) opRequireModuleDefer(specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
	mid, started, err := vm.requireModuleDeferGraph(vm.currentReferrer(), specifier, attrs)
	if err != nil {
		return value.Undefined, err
	}
	// The started modules are the importing module's own pending async dependencies from here on: its
	// post-prologue dep-await loop joins them, after every LATER import in the same prologue has had its
	// turn. See startAsyncDependencies.
	vm.adoptAsyncDependencies(started)
	return vm.deferredNamespace(mid)
}

// requireModuleDeferGraph is the half both `import defer` arms share: load and link the requested
// graph, then START the top-level-await modules within it. Those cannot be deferred — a later property
// access has no way to wait for them — so InnerModuleEvaluation folds them into the IMPORTING module's
// evaluation list, right here, in the deferred request's position. Everything else stays unevaluated.
// The started modules are returned for the caller to join in the way that fits its phase.
func (vm *VM) requireModuleDeferGraph(referrer, specifier string, attrs bytecode.ImportAttrs) (int, []int, error) {
	mid, err := vm.loadModuleGraph(referrer, specifier, attrs)
	if err != nil {
		return 0, nil, err
	}
	started, aerr := vm.startAsyncDependencies(mid)
	if aerr != nil {
		return 0, nil, aerr
	}
	return mid, started, nil
}

// loadModuleDeferInto is loadModuleInto's defer-phase counterpart, behind `import.defer(specifier)`:
// it settles promCell with the module's deferred namespace once the graph has LOADED. A load failure
// — an unresolvable specifier, an unparseable module anywhere in the graph — rejects instead. The
// module is not evaluated, and resolving a promise with a deferred namespace does not evaluate it
// either: the namespace's "then" is symbol-like, so the thenable probe reads the object's own slots
// and finds nothing.
func (vm *VM) loadModuleDeferInto(promCell uint32, referrer, specifier string, attrs bytecode.ImportAttrs) error {
	ns, err := vm.requireModuleDeferJoined(referrer, specifier, attrs)
	if err != nil {
		if te, ok := err.(*ThrownError); ok {
			vm.rejectPromise(promCell, te.Value)
			return nil
		}
		return err // engine fault
	}
	return vm.resolvePromise(promCell, ns)
}

// requireModuleDeferJoined is opRequireModuleDefer for the DYNAMIC arm: the same graph load and
// async-dependency start, but it JOINS them here instead of handing them to an importing module's
// dep-await loop. There is no such loop to hand them to — an `import.defer()` runs from a promise job,
// long after the module prologue that could have awaited anything, and it is this call's own promise
// that must not settle before the graph's unavoidable top-level awaits have.
func (vm *VM) requireModuleDeferJoined(referrer, specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
	mid, started, err := vm.requireModuleDeferGraph(referrer, specifier, attrs)
	if err != nil {
		return value.Undefined, err
	}
	if jerr := vm.joinAsyncDependencies(started); jerr != nil {
		return value.Undefined, jerr
	}
	return vm.deferredNamespace(mid)
}
