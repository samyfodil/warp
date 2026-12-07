package runtime

// Dynamic import(): `import(specifier)` returns a Promise for the resolved module's namespace
// object. An imported module is one more first-class module (its own artifact + constant pool +
// scope object), registered in vm.modules, with two differences from eval: (1) the artifact is
// compiled in MODULE mode, so its <main> ends by building and RETURNING the namespace object; (2) it
// runs against a FRESH scope object, isolating its top-level bindings from the global object.
//
// The VM is format-agnostic: SetImportResolver installs the host hook that turns a specifier into a
// runnable artifact. A re-import of the same resolved path reuses the cached namespace, so a module
// body evaluates once. The namespace is a Module Namespace exotic (namespace.go). Static re-exports
// and `import` declarations link at the importing module's <main> via OpRequireModule
// (resolveModule); a re-export from a module still being evaluated reads its live scope object.
// Loading is synchronous and a dynamic import()'s promise settles inside the op.
//
// The SOURCE PHASE (`import.source(...)` / `import source x from "m"`) shares this machinery through
// [[ModuleSource]]. A Source Text Module Record, which is everything this engine compiles for itself,
// has none, so GetModuleSource throws a SyntaxError; a module source only exists where the HOST
// resolved the request to a record of another kind (ModuleRecord.SourceClass).
//
// The DEFER PHASE (`import.defer(...)` / `import defer * as ns from "m"`) is moduledefer.go. It splits
// the load-and-evaluate step in two (registerLoadedModule and evaluateModuleBody), so a deferred
// import can stop between them and leave the module at status modLinked; resolveModule picks such a
// module up on the next EAGER import.

import (
	"errors"
	"sort"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// ErrModuleSyntax marks an import-resolver failure that is a MODULE PARSE failure — the source was
// fetched but is not a syntactically valid Module — as opposed to a host resolution failure (no such
// module, a read error, an unsupported format). The spec splits these: HostLoadImportedModule's
// ParseModule step produces SyntaxError objects (16.2.1.6.1), while a host that cannot find or fetch
// the module rejects with a host-defined error, conventionally a TypeError. The resolver hook is what
// parses, so only the host can tell the two apart; wrapping its error with %w and ErrModuleSyntax is
// how it says "this one is a SyntaxError".
//
// Only a genuine syntax/early error qualifies. An engine gap (parser.ErrUnsupported /
// compiler.ErrUnsupported — syntax we simply do not compile yet) must NOT be reported as a
// SyntaxError: that would turn a coverage hole into a spurious conformance pass for every test that
// asserts an invalid module rejects with SyntaxError.
var ErrModuleSyntax = errors.New("vm: module is not syntactically valid")

// SetImportResolver installs the hook dynamic import() uses to resolve a specifier to a module
// artifact. referrerPath is the importing module's resolved path ("" for the main program); the
// resolver returns the artifact plus a stable resolvedPath (the dedup key and the referrer for the
// module's own nested imports). Without a resolver, import() rejects with a TypeError. An error
// wrapping ErrModuleSyntax rejects with a SyntaxError instead.
//
// This is the attribute-blind form; see SetImportResolverAttrs for a host that wants to honor import
// attributes.
func (vm *VM) SetImportResolver(fn func(referrerPath, specifier string) (*bytecode.Artifact, string, error)) {
	vm.importResolver = func(referrer, specifier string, _ bytecode.ImportAttrs) (*bytecode.Artifact, string, error) {
		return fn(referrer, specifier)
	}
}

// SetImportResolverAttrs is SetImportResolver, but the hook also receives the request's import
// attributes — a static `with {...}` clause's, or a dynamic import()'s options bag's — so it can select a
// different module for the same specifier (a `type: "text"`/`"bytes"`/`"json"` request, say) instead of
// compiling the source as JavaScript. attrs is nil/empty for an ordinary request with no attributes.
func (vm *VM) SetImportResolverAttrs(fn func(referrerPath, specifier string, attrs bytecode.ImportAttrs) (*bytecode.Artifact, string, error)) {
	vm.importResolver = fn
}

// opImport implements the OpImport instruction: it returns a Promise for import(ToString(specV)). A
// throwing ToString rejects the promise (IfAbruptRejectPromise) rather than throwing synchronously,
// so a surrounding try/catch does not see it — only the promise's rejection handler does. A returned
// error is an engine fault (e.g. allocation failure), not a JS throw.
func (vm *VM) opImport(specV, optionsV value.Value) (value.Value, error) {
	return vm.evaluateImportCall(specV, optionsV, bytecode.PhaseEvaluation)
}

// opImportSource implements OpImportSource — `import.source(specifier [, options])`, EvaluateImportCall
// with phase = source. Same promise protocol as opImport; see loadModuleSourceInto for how the phase
// changes what the promise settles with.
func (vm *VM) opImportSource(specV, optionsV value.Value) (value.Value, error) {
	return vm.evaluateImportCall(specV, optionsV, bytecode.PhaseSource)
}

// opImportDefer implements OpImportDefer — `import.defer(specifier [, options])`, EvaluateImportCall
// with phase = defer. Same promise protocol as opImport; the promise settles with the module's
// DEFERRED namespace once its graph has loaded (see loadModuleDeferInto).
func (vm *VM) opImportDefer(specV, optionsV value.Value) (value.Value, error) {
	return vm.evaluateImportCall(specV, optionsV, bytecode.PhaseDefer)
}

// evaluateImportCall is EvaluateImportCall (13.3.10.1.1), shared by every phase: NewPromiseCapability,
// ToString(specifier) with IfAbruptRejectPromise, GetOptionsObject + the attribute reads, then
// HostLoadImportedModule for the requested phase. Nothing here throws synchronously — every
// JS-observable failure rejects the returned promise — so a surrounding try/catch never sees it.
func (vm *VM) evaluateImportCall(specV, optionsV value.Value, phase bytecode.ImportPhase) (value.Value, error) {
	prom, promCell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	// The promise lives in this call alone until it returns it, and the steps below run JS: the
	// specifier's ToString, the attributes' getters, a host hook that evaluates the module.
	vm.livePromCells = append(vm.livePromCells, promCell)
	defer func() { vm.livePromCells = vm.livePromCells[:len(vm.livePromCells)-1] }()
	spec, serr := vm.toStringErr(specV)
	if serr != nil {
		if te, ok := serr.(*ThrownError); ok {
			vm.rejectPromise(promCell, te.Value)
			return prom, nil
		}
		return value.Undefined, serr // engine fault
	}
	// GetOptionsObject + read the "with" import attributes (spec EvaluateImportCall steps 8-11): a
	// non-object/non-undefined options, a throwing attribute getter, or a non-object "with" rejects the
	// promise. attrs is what selects a different module for the same specifier (a resolver honoring
	// SetImportResolverAttrs) — the reads themselves are observable even for a resolver that ignores them.
	attrs, rejected, ferr := vm.applyImportOptions(promCell, optionsV)
	if ferr != nil {
		return value.Undefined, ferr // engine fault
	} else if rejected {
		return prom, nil
	}
	if vm.dynamicImportHook != nil && phase == bytecode.PhaseEvaluation {
		return prom, vm.hostDynamicImport(promCell, spec, attrs)
	}
	load := vm.loadModuleInto
	switch phase {
	case bytecode.PhaseSource:
		load = vm.loadModuleSourceInto
	case bytecode.PhaseDefer:
		load = vm.loadModuleDeferInto
	}
	// HostLoadImportedModule (13.3.10.1 step 12) always completes asynchronously, so the
	// resolve/link/evaluate work is deferred to the next microtask-queue drain (see deferModuleLoad).
	// The referrer is the module (or named script) running the import() NOW: the load runs later, from
	// a promise job.
	if ferr := vm.deferModuleLoad(promCell, vm.currentReferrer(), spec, attrs, load); ferr != nil {
		return value.Undefined, ferr // engine fault
	}
	return prom, nil
}

// deferModuleLoad schedules load(promCell, specifier) to run on the NEXT microtask-queue drain
// instead of inline: a dynamic import() must not preempt the caller's own in-progress synchronous
// evaluation (language/module-code/verify-dfs.js), and the spec routes every HostLoadImportedModule
// through a host-defined async completion.
//
// Implemented as an ordinary ReactNormal microtask on a synchronously-fulfilled throwaway promise,
// with a host function as the handler. derived=0 mirrors hostAsyncIterDisposeUnwrap's reaction:
// nothing settles a "derived" promise at ref 0 (mem's reserved null zone).
//
// The kickoff promise is fulfilled with the import's OWN promise object, not undefined, because that
// roots it: until load() settles it, promCell is reachable from nowhere in the arena (the handler
// holds it only as a cell number in a Go closure). The queued reaction is traced through markRoots,
// and through its source the kickoff's result (TestDynamicImportPromiseRootedUntilLoad).
func (vm *VM) deferModuleLoad(promCell uint32, referrer, specifier string, attrs bytecode.ImportAttrs, load func(uint32, string, string, bytecode.ImportAttrs) error) error {
	_, kickoffCell, err := vm.newPromise()
	if err != nil {
		return err
	}
	vm.settle(kickoffCell, value.PromiseFulfilled, vm.promiseObj(promCell))
	handler, herr := vm.DefineHostFunc(func(_ *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		return value.Undefined, load(promCell, referrer, specifier, attrs)
	})
	if herr != nil {
		return herr
	}
	react, rerr := vm.newReaction(value.ReactNormal, kickoffCell, 0, 0, handler, value.Undefined)
	if rerr != nil {
		return rerr
	}
	vm.addReaction(kickoffCell, react)
	return nil
}

// applyImportOptions implements GetOptionsObject + the "with"/"assert" attribute reads of a dynamic
// import()'s second argument. It returns rejected=true (having rejected promCell) on any JS-observable
// failure — options is neither undefined nor an Object, a throwing attribute getter, or a non-object
// attributes value — and otherwise leaves promCell untouched and returns the parsed attributes for the
// caller to load the module with (nil for no attributes).
func (vm *VM) applyImportOptions(promCell uint32, optionsV value.Value) (attrs bytecode.ImportAttrs, rejected bool, _ error) {
	if optionsV == value.Undefined {
		return nil, false, nil // no options: the common import(specifier) form
	}
	if !optionsV.IsObjectLike() {
		te, err := vm.newError("TypeError", "import() options argument must be an object or undefined")
		if err != nil {
			return nil, false, err
		}
		vm.rejectPromise(promCell, te)
		return nil, true, nil
	}
	withV, gerr := vm.getMember(optionsV.Ref(), "with") // Get(options, "with") — a getter may throw
	if gerr != nil {
		if te, ok := gerr.(*ThrownError); ok {
			vm.rejectPromise(promCell, te.Value)
			return nil, true, nil
		}
		return nil, false, gerr // engine fault
	}
	if withV == value.Undefined {
		return nil, false, nil // no attributes
	}
	if !withV.IsObjectLike() {
		te, err := vm.newError("TypeError", "import() 'with' attributes must be an object or undefined")
		if err != nil {
			return nil, false, err
		}
		vm.rejectPromise(promCell, te)
		return nil, true, nil
	}
	// Each own enumerable attribute value must be a String. The reads + the string-type check are
	// observable regardless of whether the installed resolver honors any of them (SetImportResolverAttrs).
	keys, kerr := vm.allOwnKeys(withV.Ref()) // EnumerableOwnPropertyNames → [[OwnPropertyKeys]] (a proxy trap may throw)
	if kerr != nil {
		if te, ok := kerr.(*ThrownError); ok {
			vm.rejectPromise(promCell, te.Value)
			return nil, true, nil
		}
		return nil, false, kerr
	}
	for _, k := range keys {
		if !k.IsString() {
			continue
		}
		kr, perr := vm.propKeyOf(k)
		if perr != nil {
			return nil, false, perr
		}
		desc, derr := vm.ownDescriptorResult(withV.Ref(), kr) // [[GetOwnProperty]] for the enumerable filter
		if derr != nil {
			if te, ok := derr.(*ThrownError); ok {
				vm.rejectPromise(promCell, te.Value)
				return nil, true, nil
			}
			return nil, false, derr
		}
		if desc == value.Undefined {
			continue
		}
		if _, ev := vm.descGet(desc, "enumerable"); !vm.toBoolean(ev) {
			continue
		}
		keyStr := vm.mem.ReadString(kr)
		v, verr := vm.getMember(withV.Ref(), keyStr) // Get the attribute value
		if verr != nil {
			if te, ok := verr.(*ThrownError); ok {
				vm.rejectPromise(promCell, te.Value)
				return nil, true, nil
			}
			return nil, false, verr
		}
		if !v.IsString() {
			te, err := vm.newError("TypeError", "import() attribute value must be a string")
			if err != nil {
				return nil, false, err
			}
			vm.rejectPromise(promCell, te)
			return nil, true, nil
		}
		if attrs == nil {
			attrs = bytecode.ImportAttrs{}
		}
		attrs[keyStr] = vm.toString(v)
	}
	return attrs, false, nil
}

// loadModuleInto resolves specifier, evaluates the module, and settles promCell with its namespace
// (or rejects it). Every JS-observable failure — no resolver, a resolver error, a throw during module
// evaluation — becomes a rejection (nil return); only an engine fault returns an error.
func (vm *VM) loadModuleInto(promCell uint32, referrer, specifier string, attrs bytecode.ImportAttrs) error {
	ns, err := vm.resolveModule(referrer, specifier, true, attrs) // dynamic import() is a link root: run the static link check
	if err != nil {
		if te, ok := err.(*ThrownError); ok {
			vm.rejectPromise(promCell, te.Value)
			return nil
		}
		return err // engine fault
	}
	// resolvePromise (not fulfill): a synchronous module's namespace fulfills directly, while an async
	// (top-level-await) module's evaluation promise is ADOPTED, so the import settles when it does.
	return vm.resolvePromise(promCell, ns)
}

// loadModuleSourceInto is loadModuleInto's source-phase counterpart: it settles promCell with the
// resolved module's ModuleSource object. The source phase runs right after the module is LOADED,
// before Link and Evaluate, so it must not evaluate anything. A load failure rejects with the host's
// error; a record with a [[ModuleSource]] fulfils with it; a Source Text Module Record rejects with
// the SyntaxError GetModuleSource (16.2.1.7.2) always throws.
func (vm *VM) loadModuleSourceInto(promCell uint32, referrer, specifier string, attrs bytecode.ImportAttrs) error {
	src, err := vm.loadModuleSource(referrer, specifier, attrs)
	if err == nil {
		return vm.resolvePromise(promCell, src)
	}
	if te, ok := err.(*ThrownError); ok {
		vm.rejectPromise(promCell, te.Value)
		return nil
	}
	return err // engine fault
}

// loadModuleSource is the whole source phase for one request: HostLoadImportedModule's LOAD step
// followed by GetModuleSource on what it resolved to. It stops at Load (no module is registered,
// linked or evaluated), so an `import source` has no effect on the target module. The result is the
// record's [[ModuleSource]] object, or a SyntaxError when the record has none (ordinary for a Source
// Text Module Record). A host resolution failure still WINS over it.
func (vm *VM) loadModuleSource(referrer, specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
	art, resolved, err := vm.hostLoadModule(referrer, specifier, attrs)
	if err != nil {
		return value.Undefined, err
	}
	var class string
	if art != nil && art.ModuleRecord != nil {
		class = art.ModuleRecord.SourceClass
	}
	src, ok, serr := vm.moduleSourceObject(resolved, class)
	if serr != nil {
		return value.Undefined, serr
	}
	if !ok {
		return value.Undefined, vm.makeThrow("SyntaxError", "the module has no source phase representation")
	}
	return src, nil
}

// resolveModule synchronously resolves+evaluates the module at specifier (relative to the current
// module) and returns its namespace object — the shared core of dynamic import() and the static
// `export … from` / `export *` link op. A module already evaluated reuses its cached namespace; one
// still being evaluated (a circular / self re-export) yields its live scope object, so a re-export can
// read its top-level bindings before its namespace exists. A JS-observable failure (no resolver, a
// resolver error, a throw during evaluation) returns a *ThrownError; an engine fault returns a plain error.
//
// For an ASYNC (top-level-await) dependency, "evaluated" is reached the moment its body STARTS (see
// module.status's doc) — the result here is then its evaluation PROMISE, not its namespace, so a caller
// that needs the namespace regardless of settlement (resolveModuleTrigger) uses resolveModuleMid instead.
func (vm *VM) resolveModule(referrer, specifier string, linkRoot bool, attrs bytecode.ImportAttrs) (value.Value, error) {
	res, _, err := vm.resolveModuleMid(referrer, specifier, linkRoot, attrs)
	return res, err
}

// resolveModuleMid is resolveModule, also returning the resolved module's table index — so a caller
// that gets back an async dependency's evaluation promise (mid.status==modEvaluated, IsAsync) can look
// past it to the module itself (resolveModuleTrigger does exactly this). mid is meaningless (0) when
// err is a host-resolution failure, before any module is ever registered.
func (vm *VM) resolveModuleMid(referrer, specifier string, linkRoot bool, attrs bytecode.ImportAttrs) (value.Value, int, error) {
	art, resolved, rerr := vm.hostLoadModule(referrer, specifier, attrs)
	if rerr != nil {
		return value.Undefined, 0, rerr // a *ThrownError: the host's TypeError, or a module SyntaxError
	}
	if mid, ok := vm.moduleByPath[resolved]; ok {
		m := vm.modules[mid]
		switch m.status {
		case modErrored:
			// Evaluate() runs a module body ONCE. A module whose top-level threw is permanently errored (step 4
			// of Evaluate): every later import re-throws the SAME value and must not re-evaluate.
			return value.Undefined, mid, &ThrownError{Value: m.evalError}
		case modEvaluated:
			// An evaluation PROMISE is present for a top-level-await module AND for a request-bearing module
			// suspended on an async dependency; its presence, not the compile-time IsAsync flag, says "adopt me".
			if m.evalPromise.IsObjectLike() {
				return m.evalPromise, mid, nil
			}
			return m.namespace, mid, nil // already evaluated: reuse the namespace
		case modLinked:
			// Loaded by a deferred import (loadModuleGraph) and never run: this EAGER import is what
			// evaluates it, here, in its own request's position — which is exactly why the defer phase does
			// not remove a module from anyone else's evaluation order.
			res, eerr := vm.evaluateModuleBody(mid)
			return res, mid, eerr
		}
		// Mid-evaluation (a circular / self re-export): the final namespace isn't returned yet, but the
		// module's top-level bindings are already published to its Module Environment Record (module.envRef,
		// by its <main> prologue), so build the live namespace over those boxes now. appendPropBox views
		// each export's box, so a binding the module initializes later is observed through this namespace.
		res, err := vm.buildModuleNamespace(mid)
		return res, mid, err
	}
	// Static link check (the spec's ResolveExport pass) ONLY at a dynamic-import() root, because Link is
	// whole-graph atomic. A static OpRequireModule (linkRoot=false) is a dependency inside an
	// already-rooted graph; checking there would mis-order errors. The error rejects the import() promise.
	if linkRoot {
		if lerr := vm.linkCheck(resolved, art); lerr != nil {
			return value.Undefined, 0, lerr
		}
	}
	mid, berr := vm.registerLoadedModule(art, resolved)
	if berr != nil {
		return value.Undefined, 0, berr
	}
	res, eerr := vm.evaluateModuleBody(mid)
	return res, mid, eerr
}

// resolveModuleTrigger is resolveModule for OpRequireModule's PhaseEvaluationTrigger arm: it
// REQUIRES (starts evaluating) specifier and returns its NAMESPACE without waiting for an async
// (top-level-await) dependency to settle: InnerModuleEvaluation starts each [[RequestedModules]]
// entry in order and moves straight to the next. Blocking here would run a suspended dependency's
// continuation ahead of a LATER sibling's turn.
//
// Safe even for a declaration that BINDS a name off the result: every binding a static import
// makes is a LIVE reference (OpAliasImport shares the exporting module's binding BOX, a namespace
// import binds the namespace OBJECT), never a snapshot taken here. Every module-level binding is
// boxed and published to its Module Environment Record in <main>'s first prologue step. What has to
// wait is this IMPORTING module's own subsequent code: OpAwaitModuleDeps is where that wait happens.
func (vm *VM) resolveModuleTrigger(specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
	res, mid, err := vm.resolveModuleMid(vm.currentReferrer(), specifier, false, attrs)
	if err != nil {
		return value.Undefined, err
	}
	if vm.promiseCellOf(res) == 0 {
		return res, nil // a synchronous dependency's namespace, or already a live namespace (mid-evaluation)
	}
	// res is an async dependency's (possibly still-pending) evaluation promise, not its namespace —
	// resolveModuleMid returns that for a caller wanting adoption/settlement (dynamic import(),
	// ShadowRealm.importValue). We want neither: the live namespace, built (or reused from cache) over
	// whatever the dependency's Module Environment Record holds RIGHT NOW.
	return vm.buildModuleNamespace(mid)
}

// suspendableModuleMain reports whether art's <main> was compiled to park at OpGenStart because the
// module REQUESTS dependencies: the compiler's suspendMain predicate (compileProgram), which this must
// mirror ("ModuleRecord.Requested is non-empty"). A module with top-level await parks too, but its
// FuncProto.IsAsync already routes it through the TLA machinery. A .warp artifact carries no
// ModuleRecord (not serialized), so it reports false; a request-bearing module does not survive a
// .warp round trip.
func suspendableModuleMain(art *bytecode.Artifact) bool {
	return art.ModuleRecord != nil && len(art.ModuleRecord.Requested) > 0
}

// moduleDepPending implements OpModuleDepPending for module mid: the evaluation promise of the first
// of mid's [[PendingAsyncDependencies]] that is still pending, or undefined when they all settled. The
// emitted loop re-runs this after every await, so "first" is enough: the loop visits every one of them
// in turn.
//
// The dependency SET is computed once (pendingAsyncDependencies) and then frozen on the module;
// that is the semantics, not a cache. InnerModuleEvaluation counts [[PendingAsyncDependencies]] in a
// single pass (16.2.1.5.3.1 step 11.d.iii.5) and never recounts. Re-deriving on every wake-up reads
// the graph as it looks LATER and deadlocks a cycle of three or more members. A frozen set can only
// join dependencies that had ALREADY parked, so the wait relation follows parking order and is acyclic.
func (vm *VM) moduleDepPending(mid int) value.Value {
	m := vm.modules[mid]
	if m.art.ModuleRecord == nil {
		return value.Undefined
	}
	if !m.asyncDepsSet {
		m.asyncDeps, m.asyncDepsSet = vm.pendingAsyncDependencies(mid), true
	}
	for _, cm := range m.asyncDeps {
		dm := vm.modules[cm]
		if cell := vm.promiseCellOf(dm.evalPromise); cell != 0 && vm.readU32(cell, value.PromStateOff) == value.PromisePending {
			return dm.evalPromise
		}
	}
	return value.Undefined
}

// pendingAsyncDependencies counts mid's [[PendingAsyncDependencies]]: its evaluation-phase requests
// in source order (settleDeps), each resolved to the module(s) the wait lands on, keeping the ones
// that are async-evaluating right now (status modEvaluated with a still-pending evaluation promise,
// what the spec's [[AsyncEvaluation]] flag marks). Called once per module, from its dep-await loop's
// first check.
//
// Which modules a request expands to is the branch at step 11.d.iii:
//
//   - a dependency in a cycle OTHER than mid's own is already popped, so step 4.a redirects the wait
//     to its [[CycleRoot]]. This engine tracks no cycle roots, so it joins every async member of that
//     component, which settles no earlier and no later than the root.
//   - a dependency in mid's OWN cycle is still on the DFS stack, so step 5 asks about THAT module
//     only; expanding it would make mid wait on cycle-mates it never requested.
//
// A member of mid's own component that has not parked yet is the mid-walk case (modEvaluating,
// [[AsyncEvaluation]] false), filtered out below. mid itself is skipped: awaiting one's own
// evaluation is a deadlock.
func (vm *VM) pendingAsyncDependencies(mid int) []int {
	joined := map[int]bool{mid: true}
	ownCycle := map[int]bool{}
	for _, cm := range vm.cycleGroup(mid) {
		ownCycle[cm] = true
	}
	var out []int
	for _, depMid := range vm.settleDeps(mid) {
		group := []int{depMid} // same component: the requested module itself
		if !ownCycle[depMid] {
			group = vm.cycleGroup(depMid) // a foreign component: stand in for its [[CycleRoot]]
		}
		for _, cm := range group {
			if joined[cm] {
				continue
			}
			dm := vm.modules[cm]
			if dm.status != modEvaluated {
				continue
			}
			cell := vm.promiseCellOf(dm.evalPromise)
			if cell == 0 || vm.readU32(cell, value.PromStateOff) != value.PromisePending {
				continue // synchronously completed, or already settled: nothing to wait for
			}
			joined[cm] = true
			out = append(out, cm)
		}
	}
	return out
}

// settleModuleDeps implements OpAwaitModuleDeps for module mid: block (drain) until every ASYNC
// (top-level-await) module directly requested by mid (PhaseEvaluation requests only; `import
// source`/`import defer` dependencies are never evaluated) has settled. Walking Requested again is a
// cache hit through the same import resolver, not a re-parse.
func (vm *VM) settleModuleDeps(mid int) error {
	m := vm.modules[mid]
	if m.art.ModuleRecord == nil {
		return nil
	}
	pending := func() bool {
		for _, depMid := range vm.settleDeps(mid) {
			// A dependency inside a cycle is not done when IT is done — spec routes the whole strongly
			// connected component through one [[CycleRoot]], whose [[TopLevelCapability]] is what settles,
			// so waiting on the member we happen to import lets a sibling of that member still be running.
			// (pending-async-dep-from-cycle: importing a cycle LEAF that finishes before its cycle root.)
			for _, cm := range vm.cycleGroup(depMid) {
				dm := vm.modules[cm]
				if dm.status != modEvaluated || !dm.art.Funcs[0].IsAsync {
					continue
				}
				if cell := vm.promiseCellOf(dm.evalPromise); cell != 0 && vm.readU32(cell, value.PromStateOff) == value.PromisePending {
					return true
				}
			}
		}
		return false
	}
	if !pending() {
		return nil
	}
	return vm.drainMicrotasks()
}

// settleDeps is the set a module's dep-await loop has to join: its evaluation-phase requests
// (evalDeps) plus the top-level-await modules its own `import defer` declarations spliced into its
// evaluation list (module.deferAsync). Not folded into evalDeps: that models the [[RequestedModules]]
// edge set, which cycleGroup walks, and a spliced module is an [[AsyncParentModules]] edge. The
// spliced modules go last, which is not observable: the loop awaits ONE pending dependency at a time
// and re-checks.
func (vm *VM) settleDeps(mid int) []int {
	deps := vm.evalDeps(mid)
	if extra := vm.modules[mid].deferAsync; len(extra) > 0 {
		deps = append(deps, extra...)
	}
	return deps
}

// evalDeps returns the mids of the modules that mid requests for EVALUATION — its [[RequestedModules]]
// resolved through the same host resolver (a cache hit; every specifier was resolved once already by
// the prologue), skipping any that never registered, which is exactly the source/defer-phase requests
// that must not be evaluated at all.
func (vm *VM) evalDeps(mid int) []int {
	m := vm.modules[mid]
	if m.art.ModuleRecord == nil {
		return nil
	}
	var out []int
	for _, spec := range m.art.ModuleRecord.Requested {
		_, resolved, err := vm.hostLoadModule(m.path, spec, m.art.ModuleRecord.RequestAttrs[spec])
		if err != nil {
			continue // a host-resolution failure surfaces through the ordinary require path, not here
		}
		if depMid, ok := vm.moduleByPath[resolved]; ok {
			out = append(out, depMid)
		}
	}
	return out
}

// cycleGroup returns the modules mutually reachable with mid over the evaluation-dependency graph:
// its strongly connected component, the set spec collapses onto one [[CycleRoot]]. mid is always a
// member. Forward reachability plus one reachability test per candidate is O(V*(V+E)) over a
// program's import graph (tens of modules); Tarjan is the upgrade if that ever shows.
func (vm *VM) cycleGroup(mid int) []int {
	forward := map[int]bool{}
	var walk func(int)
	walk = func(n int) {
		if forward[n] {
			return
		}
		forward[n] = true
		for _, d := range vm.evalDeps(n) {
			walk(d)
		}
	}
	walk(mid)
	if len(forward) == 1 {
		return []int{mid}
	}
	reaches := func(from int) bool { // can `from` get back to mid?
		seen := map[int]bool{}
		var back func(int) bool
		back = func(n int) bool {
			if n == mid {
				return true
			}
			if seen[n] {
				return false
			}
			seen[n] = true
			for _, d := range vm.evalDeps(n) {
				if back(d) {
					return true
				}
			}
			return false
		}
		return back(from)
	}
	group := make([]int, 0, len(forward))
	for n := range forward {
		if n == mid || reaches(n) {
			group = append(group, n)
		}
	}
	sort.Ints(group) // deterministic order — map iteration is not
	return group
}

// importMetaObject returns the running module's `import.meta` object — an ordinary, extensible object
// with a null [[Prototype]] (ObjectCreate(null) + HostGetImportMetaProperties, which adds nothing
// here). It is created once per module and cached on module.metaObj, so every import.meta in a module
// yields the SAME object.
func (vm *VM) importMetaObject() (value.Value, error) {
	if vm.curMid >= len(vm.modules) {
		return value.Undefined, vm.makeThrow("SyntaxError", "import.meta is only valid in a module")
	}
	m := vm.modules[vm.curMid]
	if m.metaObj != 0 {
		return value.NewObject(m.metaObj), nil
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, 0) // null [[Prototype]]
	vm.modules[vm.curMid].metaObj = obj.Ref()
	if vm.importMetaHook != nil { // HostGetImportMetaProperties + HostFinalizeImportMeta
		if herr := vm.importMetaHook(m.path, obj); herr != nil {
			return value.Undefined, herr
		}
	}
	return obj, nil
}

// makeThrow builds a fresh error of the given kind and wraps it as a *ThrownError (a JS-observable
// throw), or returns a plain engine error if the error object cannot be built.
func (vm *VM) makeThrow(kind, msg string) error {
	ev, err := vm.newError(kind, msg)
	if err != nil {
		return err
	}
	return &ThrownError{Value: ev}
}

// opRequireModule implements OpRequireModule: synchronously resolve the module named by spec, START it
// evaluating if it hasn't already, and return its namespace (or its live namespace mid-evaluation, or —
// PhaseEvaluationTrigger only — a still-async-and-suspended dependency's live namespace, never waiting
// for it to settle). A failure throws.
//
// phase is the ModuleRequest's [[Phase]]. PhaseSource LOADS the module and returns its
// [[ModuleSource]], which InitializeEnvironment (16.2.1.6.4 step 7.d.v) binds; a Source Text Module
// Record's is empty, so the SyntaxError of step 7.d.v.2 comes back. A host resolution failure still
// wins (it happens during Load, before Link). PhaseDefer loads and links the whole requested graph
// and returns the deferred namespace without evaluating. PhaseEvaluationTrigger is what the compiler
// emits for every ordinary static `import`/re-export (resolveModuleTrigger); plain PhaseEvaluation is
// reached only by emitNamespaceReturn's REPEAT requires, so the block-drain there is a safety net.
func (vm *VM) opRequireModule(spec value.Value, phase bytecode.ImportPhase) (value.Value, error) {
	specifier := vm.toString(spec)
	attrs := vm.currentRequestAttrs(specifier)
	switch phase {
	case bytecode.PhaseSource:
		return vm.loadModuleSource(vm.currentReferrer(), specifier, attrs)
	case bytecode.PhaseDefer:
		return vm.opRequireModuleDefer(specifier, attrs)
	case bytecode.PhaseEvaluationTrigger:
		return vm.resolveModuleTrigger(specifier, attrs)
	}
	ns, err := vm.resolveModule(vm.currentReferrer(), specifier, false, attrs) // static import/re-export: part of an existing link root
	if err != nil {
		return value.Undefined, err
	}
	cell := vm.promiseCellOf(ns)
	if cell == 0 {
		return ns, nil
	}
	// An async dependency still suspended past its first `await`, reached here only as
	// emitNamespaceReturn's redundant re-require: draining is a no-op in the ordinary case and a safety
	// net otherwise.
	if derr := vm.drainMicrotasks(); derr != nil {
		return value.Undefined, derr
	}
	switch vm.readU32(cell, value.PromStateOff) {
	case value.PromiseFulfilled:
		return vm.readCellValue(cell, value.PromResultOff), nil
	case value.PromiseRejected:
		return value.Undefined, &ThrownError{Value: vm.readCellValue(cell, value.PromResultOff)}
	default:
		return value.Undefined, vm.makeThrow("TypeError", "async module dependency never settled")
	}
}

// opAliasImport implements OpAliasImport: rebind the import local in register localReg to the box
// backing export `name` of the namespace in nsReg, making the import a LIVE view of the exporter's
// binding. buildModuleNamespace backs each export entry with the defining module's box (appendPropBox),
// so that box IS the exporter's binding cell — sharing it makes a later write in the exporter (or an
// initialization that flips the box out of its TDZ) observable through the imported name. The local's
// Module Environment Record slot is rebound too, so a re-export of the import stays live. A namespace
// without an own box for the name leaves the register untouched (the caller's snapshot store stands).
func (vm *VM) opAliasImport(frame mem.Ref, localReg, nsReg, nameConst uint16) error {
	name, ok := vm.propName(nameConst)
	if !ok {
		return badNameIndex(nameConst)
	}
	nsv := vm.getReg(frame, nsReg)
	if !nsv.IsObjectLike() {
		return nil
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	eCell, eOff, _, found := vm.ownEntry(nsv.Ref(), keyRef)
	if !found {
		return nil
	}
	shared := vm.entryRaw(eCell, eOff) // a namespace entry is a shared KindBox slot
	if !shared.IsBox() || shared.Ref() == 0 {
		return nil
	}
	vm.setReg(frame, localReg, shared)
	vm.aliasModuleEnvSlot(localReg, shared.Ref())
	return nil
}

func (vm *VM) aliasModuleEnvSlot(localReg uint16, box uint32) {
	m := vm.modules[vm.curMid]
	if m.envRef == 0 {
		return
	}
	shapeIdx := m.art.Funcs[0].EnvShapeIdx
	if int(shapeIdx) >= len(m.envShapes) {
		return
	}
	for i, reg := range m.envShapes[shapeIdx].regs {
		if reg == localReg {
			vm.envSetSlotBox(m.envRef, uint32(i), box)
			return
		}
	}
}

// opReexportStar copies every string export of srcNs (except "default", and except names already own
// on ns) into ns — the runtime of `export * from`. Symbol keys (Symbol.toStringTag) are not copied.
func (vm *VM) opReexportStar(nsRef, srcRef uint32) error {
	type kv struct {
		keyRef uint32
		v      value.Value
	}
	def, err := vm.internPropKey("default")
	if err != nil {
		return err
	}
	var copyList []kv
	vm.forEachEntry(srcRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.isSymbolKey(nameRef) || nameRef == def { // an interned key is the text's one ref
			return true
		}
		if _, _, _, found := vm.ownEntry(nsRef, nameRef); found {
			return true // a local/named export already provides this name
		}
		copyList = append(copyList, kv{nameRef, vm.entryValue(cellRef, eOff)})
		return true
	})
	for _, e := range copyList {
		if _, err := vm.setPropResult(nsRef, e.keyRef, e.v); err != nil {
			return err
		}
	}
	return nil
}

// runModuleMain runs an imported module's <main> (func 0) on a fresh frame and returns its
// completion value — which, for a module-mode artifact, is the namespace object. Like runEvalModule
// but a module's top-level `this` is undefined (not the global object). dispatch switches to module
// mid on entry and restores the caller's module on return.
func (vm *VM) runModuleMain(mid int) (value.Value, error) {
	fn := &vm.modules[mid].art.Funcs[0]
	frame, err := vm.pushFrame(frameSlots(fn))
	if err != nil {
		return value.Undefined, err
	}
	defer vm.mem.PopFrame(frame)
	vm.writeThis(frame, fn.NumRegs, value.Undefined)
	if e := vm.installModuleFrameEnv(frame, fn, fn.NumRegs, mid); e != nil { // publish the module's bindings to module.envRef
		return value.Undefined, e
	}
	handlerBase := vm.handlerSP()
	res, rerr := vm.dispatch(frame, int(vm.fnRef(mid, 0)), int(fn.Entry), handlerBase)
	vm.setHandlerSP(handlerBase)
	if rerr != nil {
		return value.Undefined, rerr
	}
	// The <main>'s body has run (its bindings published, its imports + re-export sources evaluated); build
	// the live namespace over the published boxes. Without a static module record — a .warp module, whose
	// link metadata is not (yet) serialized — fall back to the <main>'s value-snapshot namespace (its
	// return value), which the namespace trailer already built from the same boxed bindings.
	if vm.modules[mid].art.ModuleRecord == nil {
		return res, nil
	}
	if vm.syntheticHook != nil {
		if err := vm.evaluateSynthetic(mid); err != nil {
			return value.Undefined, err
		}
	}
	return vm.buildModuleNamespace(mid)
}

// evaluateSynthetic offers module mid, whose <main> has published its bindings, to the host's
// synthetic-module hook.
func (vm *VM) evaluateSynthetic(mid int) error {
	m := vm.modules[mid]
	return vm.syntheticHook(m.art, m.path, func(local string, v value.Value) error {
		box := vm.boxForBinding(mid, local)
		if box == 0 {
			return errors.New("vm: synthetic module " + m.path + " has no binding " + local)
		}
		vm.writeBox(box, v)
		return nil
	})
}
