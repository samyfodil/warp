package runtime

// eval: parse+compile a source string into its own module, then run it. This is INDIRECT eval — the
// eval'd code's top-level `var`/`function` become globals and free names resolve against the global
// object, so eval sees and mutates the shared global scope (spec-correct sloppy indirect eval). The
// eval'd unit is a first-class module (its own artifact + constant pool), registered in the VM's
// module table; a function value it creates carries that module id, so escaping closures and
// cross-module calls resolve correctly with no copying. Direct eval (reading the caller's
// function-local registers) is infeasible on a fixed-register VM and is treated as indirect.
//
// Compiled artifacts are cached process-globally by source so a repeated eval skips parse+compile;
// per-VM, a module is memoized by artifact AND by the artifact-cache key, so neither a repeat eval nor
// a recompile after a cache eviction builds a second one. (Distinct eval SOURCES still accumulate
// modules within a VM — reclaiming an unreferenced one is a later refinement that belongs to the
// collector, since a module is referenced by escaped closures, live frames and IC sites.)

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// evalCache is a fixed-size process-global cache of compiled eval artifacts, keyed by source text.
// It lives in Go (not vm.mem): compiled code is immutable and VM-independent. Eviction keeps the
// most-used: when full, the entry with the fewest hits (oldest lastTS as tiebreak) is dropped.
// O(n) eviction scan, fine at n=evalCacheMax; switch to a heap if the cache grows.
const evalCacheMax = 128

type evalCacheEntry struct {
	art    *bytecode.Artifact
	hits   int
	lastTS time.Time
}

// evalModKey identifies a PER-VM eval module. `key` is the caller's own artifact-cache key — an
// evalCacheKey or a directEvalKey, both comparable structs — so the module registry splits exactly
// where the artifact cache splits, with no second notion of "same source". `scope` is carried because
// a module is BUILT against one: today every scopeObj is the global object so it cannot differ, but
// it will once module bodies get private scopes, and reusing across scopes would then bind vars in
// the wrong place.
type evalModKey struct {
	key   any
	scope uint32
}

// evalCacheKey: the same source compiles differently for eval CODE vs a Script — eval code's top-level
// let/const are eval-scoped (CompileEvalCode), a Script's are global lexicals (Compile) — so deletable is
// part of the key.
type evalCacheKey struct {
	src       string
	deletable bool
	name      string // the script name a unit's stack frames report (EvalScriptNamed); "" for eval code
	// lineOffset and columnOffset are the unit's ScriptOrigin offsets, which its module keeps.
	lineOffset, columnOffset int
	// wrapped marks a CompileFunction unit: params is its parameters joined by commas, extensions the
	// number of its context extensions.
	wrapped    bool
	params     string
	extensions int
	// disabled are the features the parse was without, which decide what it accepts.
	disabled Feature
	eager    bool // ScriptOrigin.EagerCompile
}

// evalUnit registers a compiled unit in the live VM and runs its <main> against the global scope —
// the single path behind `eval`, EvalScript and EvalProgram. deletable is CreateGlobalVarBinding's
// D flag (eval code: true; Script: false).
//
// The GlobalDeclarationInstantiation early errors run BEFORE the module is built (and pre-create
// anything), so a redeclaration / restricted-global / non-configurable conflict throws with no
// bindings created.
//
// scriptName, when not empty, is the Script's name (EvalScriptNamed): it becomes the unit's referrer, so
// an import() in the script — or in a function it defines, whenever that runs — resolves against it, as
// GetActiveScriptOrModule hands HostLoadImportedModule the Script Record.
func (vm *VM) evalUnit(art *bytecode.Artifact, deletable bool, cacheKey any, scriptName string, origin unitOrigin) (value.Value, error) {
	// The GlobalDeclarationInstantiation early errors are a SCRIPT (main / $262.evalScript) check.
	// Indirect eval's top-level lexicals are eval-scoped (a throwaway declarative record), so they do
	// not redeclare a global binding — `eval('let x'); eval('let x')` is fine. deletable marks eval code,
	// which still runs EvalDeclarationInstantiation's CanDeclareGlobalFunction/Var check (so
	// `eval("function NaN(){}")` is a TypeError and a sibling `var` doesn't leak).
	if !deletable {
		if derr := vm.checkGlobalDeclarations(art); derr != nil {
			return value.Undefined, derr
		}
	} else if derr := vm.checkEvalGlobalDeclarations(art); derr != nil {
		return value.Undefined, derr
	}
	mid, merr := vm.registerEvalModule(art, deletable, cacheKey)
	if merr != nil {
		return value.Undefined, merr
	}
	if scriptName != "" && vm.modules[mid].art.ModuleRecord == nil {
		vm.modules[mid].path = scriptName
		vm.modules[mid].resource = scriptName
	}
	vm.setOrigin(mid, origin)
	vm.perfBasicUnit(mid)
	return vm.runEvalModule(mid)
}

var (
	evalCacheMu sync.Mutex
	evalCache   = make(map[evalCacheKey]*evalCacheEntry, evalCacheMax)
)

func evalCacheGet(key evalCacheKey) (*evalCacheEntry, bool) {
	evalCacheMu.Lock()
	e, ok := evalCache[key]
	if ok {
		e.hits++
		e.lastTS = time.Now()
	}
	evalCacheMu.Unlock()
	if !ok {
		return nil, false
	}
	return e, true
}

func evalCachePut(key evalCacheKey, e *evalCacheEntry) {
	evalCacheMu.Lock()
	defer evalCacheMu.Unlock()
	if _, ok := evalCache[key]; ok {
		return
	}
	if len(evalCache) >= evalCacheMax {
		var victim evalCacheKey
		var ve *evalCacheEntry
		for k, e := range evalCache {
			if ve == nil || e.hits < ve.hits || (e.hits == ve.hits && e.lastTS.Before(ve.lastTS)) {
				victim, ve = k, e
			}
		}
		delete(evalCache, victim)
	}
	e.hits, e.lastTS = 1, time.Now()
	evalCache[key] = e
}

// hostEval is the global `eval` function. eval CODE's top-level var/function bindings are deletable
// (configurable), unlike a Script's — so the global vars it creates are configurable.
func hostEval(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	src := arg(args, 0)
	code, ok, err := vm.evalSourceOf(src)
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return src, nil // eval of a non-string returns the argument unchanged
	}
	return vm.evalSourceNamed("", code, true, unitOrigin{evalFrom: vm.curMid + 1})
}

// unitOrigin is what an added unit's import() reports of where it came from: its [[HostDefined]],
// or the unit whose eval made it (mid+1; 0 for none), whose referrer it shares, as V8's eval code
// shares the eval caller's script.
type unitOrigin struct {
	hostDefined value.Value
	evalFrom    int
	// lineOffset and columnOffset are the ScriptOrigin's.
	lineOffset, columnOffset int
	// wrapped makes the unit CompileFunction's: params are the function's, extensions the number of
	// its context extensions.
	wrapped    bool
	params     []string
	extensions int
	// store keeps the unit, when it is a named script's or CompileFunction's: the VM's when nil.
	store UnitCache
	eager bool // ScriptOrigin.EagerCompile
}

func (vm *VM) setOrigin(mid int, o unitOrigin) {
	m := vm.modules[mid]
	if o.hostDefined != (value.Value{}) {
		m.hostDefined = o.hostDefined
	}
	m.lineOffset, m.columnOffset = o.lineOffset, o.columnOffset
	if o.evalFrom != 0 && o.evalFrom-1 != mid {
		m.evalFrom = o.evalFrom
		m.evalSite = vm.evalSiteOf()
	}
}

// EvalScript runs source as global Script code — the engine entry behind the test262 $262.evalScript.
// It is indirect eval EXCEPT a Script's top-level var/function bindings are NON-deletable
// (configurable:false), which is the one observable difference from eval.
func (vm *VM) EvalScript(source string) (value.Value, error) {
	return vm.evalSource(source, false)
}

// EvalScriptNamed is EvalScript for a script with a name: the file name its stack frames report
// ("at f (name:line:col)"). A host's own helper code can be named InternalScriptName to keep its
// frames out of stack traces.
func (vm *VM) EvalScriptNamed(name, source string) (value.Value, error) {
	return vm.evalSourceNamed(name, source, false, unitOrigin{})
}

// EvalScriptHostDefined is EvalScriptNamed for a script whose unit carries hostDefined as its
// [[HostDefined]]: what the dynamic import hook is handed for an import() in its code.
func (vm *VM) EvalScriptHostDefined(name, source string, hostDefined value.Value) (value.Value, error) {
	return vm.evalSourceNamed(name, source, false, unitOrigin{hostDefined: hostDefined})
}

// evalSource parses+compiles source into its own module and runs it against the global scope. deletable
// is CreateGlobalVarBinding's D flag (eval code: true; Script: false).
func (vm *VM) evalSource(source string, deletable bool) (value.Value, error) {
	return vm.evalSourceNamed("", source, deletable, unitOrigin{})
}

// evalSourceNamed is evalSource with the unit's script name. Unnamed eval code parses as "<eval>",
// which is also how a stack trace tells eval code's top level ("at eval (...)") from a Script's.
func (vm *VM) evalSourceNamed(name, source string, deletable bool, origin unitOrigin) (value.Value, error) {
	key := evalCacheKey{src: source, deletable: deletable, name: name, lineOffset: origin.lineOffset,
		columnOffset: origin.columnOffset, wrapped: origin.wrapped, params: strings.Join(origin.params, ","),
		extensions: origin.extensions, disabled: vm.disabled, eager: origin.eager}
	e, ok := evalCacheGet(key)
	store := origin.store
	if store == nil {
		store = vm.unitCache
	}
	persist := !ok && (origin.wrapped || name != "" && !deletable) && store != nil
	if persist {
		if a := cachedUnit(store, key); a != nil {
			e, ok = &evalCacheEntry{art: a}, true
			evalCachePut(key, e)
		}
	}
	if !ok {
		parseName := name
		if parseName == "" {
			parseName = "<anonymous>"
			if deletable {
				parseName = "<eval>"
			}
		}
		var prog *ast.Program
		var perr error
		opts := vm.ParseOptions()
		if origin.eager {
			opts = append(opts, parser.EagerCompile())
		}
		if origin.wrapped {
			prog, perr = parser.ParseWrapped(parseName, source, origin.params, origin.extensions, opts...)
		} else {
			prog, perr = parser.Parse(parseName, source, opts...)
		}
		if perr != nil {
			return vm.throwCompileError(perr, origin.lineOffset, origin.columnOffset)
		}
		// eval code's top-level let/const are eval-scoped (CompileEvalCode); a Script's ($262.evalScript,
		// deletable=false) are global lexicals (Compile).
		compileFn := compiler.Compile
		if deletable {
			compileFn = compiler.CompileEvalCode
		}
		a, cerr := compileFn(prog)
		if cerr != nil {
			return vm.throwCompileError(cerr, origin.lineOffset, origin.columnOffset)
		}
		if persist {
			storeUnit(store, key, a)
		}
		e = &evalCacheEntry{art: a}
		evalCachePut(key, e)
	}
	if store != nil && (origin.wrapped || name != "" && !deletable) {
		vm.noteProfiled(e.art, store, key)
	}
	return vm.evalUnit(e.art, deletable, key, name, origin)
}

// registerEvalModule builds (or reuses) the module for an added unit and returns its module id.
// Its scope is the CALLER's scope (indirect eval shares the surrounding scope) — today that is the
// global object, so eval reads and creates globals; when ES modules get private scopes, an eval in a
// module body will link to that module's scope instead, with no change here.
//
// It also installs the unit's LOWERED form: vcode is written into the flat per-function tables at
// this unit's block of ids, the native fn table is grown so the machine-code call stub can reach the
// new entries, and PGO gets its own per-unit cells. A unit with no vcode leaves nil slots and is
// bytecode-only.
func (vm *VM) registerEvalModule(art *bytecode.Artifact, deletable bool, cacheKey any) (int, error) {
	scope := vm.globalObj
	if vm.curMid < len(vm.modules) {
		// Indirect eval shares the CALLER's scope — but only within one realm. PerformEval binds
		// against evalRealm.[[GlobalEnv]], and evalRealm is the eval function's realm, so
		// `otherRealm.eval(…)` / `$262.evalScript` in another realm must build against THAT realm's
		// global, not the caller's. Inheriting it unconditionally gave a cross-realm eval unit the
		// caller's global as its module scope, which is both the wrong place for its var bindings and a
		// lie about which realm the functions it defines belong to (functionRealmRef reads it as the
		// [[Realm]] slot). Identical whenever the caller's scope is the running realm's global, which
		// is every single-realm program.
		if s := vm.modules[vm.curMid].scopeObj; s == vm.globalObj || vm.realmsByGlobal == nil {
			scope = s
		}
	}
	// The artifact fast path must agree on SCOPE too. An artifact is cached process-globally by source
	// alone, so evaluating one source through two realms' eval functions reaches the same *Artifact —
	// and the unguarded lookup handed the second realm the FIRST realm's module. Every class it defined
	// then reported the wrong realm (language/expressions/class/private-*-multiple-evaluations-of-class-
	// realm.js: `C2.access.call(C1)` threw realm 1's TypeError). A miss falls through to the by-source
	// map below, which is already keyed by scope, so nothing is rebuilt twice.
	// A tagged-template site hands its tag the SAME frozen object on every evaluation of that
	// site — but "that site" is a Parse Node, and each eval / Function call parses its own. The
	// realm's template cache is keyed by module id (templateObject), so reusing one module across
	// two eval calls of the same source hands the second call the first's template objects, which
	// the spec says must differ (language/expressions/tagged-template/cache-eval-inner-function.js).
	// A source carrying template sites therefore gets a module per evaluation; reuse is skipped only
	// for that shape, which is rare, and a fresh object per eval call is what the spec asks for
	// anyway.
	perParseNode := len(art.Templates) > 0
	if mid, ok := vm.moduleByArt[art]; ok && !perParseNode && vm.modules[mid].scopeObj == scope {
		return mid, nil
	}
	// Reuse by SOURCE, not just by artifact pointer. evalCache is a process-global 128-entry LRU;
	// once a program's working set of eval'd sources exceeds it, every lookup misses and recompiles
	// to a FRESH artifact pointer, so without this a finite set of sources would grow the module list
	// without bound.
	//
	// The key carries the scope because a module is BUILT against one: every scopeObj is the global
	// object today, but a reuse across scopes would bind vars in the wrong place.
	//
	// This only ever REUSES a module; it never frees one, which is what makes it safe. Evicting
	// modules would not be: registerModule hands each module a block of flat function ids in
	// append-only tables, and a function value's target IS a flat id, so reusing an evicted block
	// would redirect an escaped `var f = eval("(function(){…})")` to a different function. Knowing a
	// module is unreferenced is a reachability question (escaped closures, live frames, suspended
	// generator/async frames, IC sites) that belongs to the collector, not to a cache.
	var modKey evalModKey
	if cacheKey != nil {
		modKey = evalModKey{cacheKey, scope}
		if mid, ok := vm.evalMod[modKey]; ok && !perParseNode {
			// Point this artifact at the module the earlier, identical source already built.
			if vm.moduleByArt == nil {
				vm.moduleByArt = make(map[*bytecode.Artifact]int)
			}
			vm.moduleByArt[art] = mid
			return mid, nil
		}
	}
	m, err := vm.buildModule(art, scope, deletable)
	if err != nil {
		return 0, err
	}
	mid := vm.registerModule(m) // claims the flat id block and pads the native tables
	if vm.moduleByArt == nil {
		vm.moduleByArt = make(map[*bytecode.Artifact]int)
	}
	vm.moduleByArt[art] = mid
	if cacheKey != nil {
		if vm.evalMod == nil {
			vm.evalMod = make(map[evalModKey]int)
		}
		vm.evalMod[modKey] = mid
	}
	// The native fn table covers its ids now: a function linked later publishes itself there, and a
	// return into it resolves through that entry.
	if err := vm.installNativeTable(); err != nil {
		return 0, err
	}
	return mid, nil
}

// runEvalModule runs the eval module's <main> (func 0) on a fresh frame and returns its completion
// value — the compiler emits <main> to return the last expression statement's value, which is exactly
// eval's result. dispatch switches to module mid on entry and restores the caller's module on return,
// so the caller resumes against its own artifact and constant pool. No microtask drain (the top-level
// Run does that).
func (vm *VM) runEvalModule(mid int) (value.Value, error) {
	fn := &vm.modules[mid].art.Funcs[0]
	frame, err := vm.pushFrame(frameSlots(fn))
	if err != nil {
		return value.Undefined, err
	}
	defer vm.mem.PopFrame(frame)
	// Indirect eval runs with `this` = the global object (globalThis).
	evalThis := value.Undefined
	if vm.globalObj != 0 {
		evalThis = value.NewObject(vm.globalObj)
	}
	vm.writeThis(frame, fn.NumRegs, evalThis)
	if e := vm.installFrameEnv(frame, fn, fn.NumRegs, value.Undefined); e != nil { // env-participating only (inert today)
		return value.Undefined, e
	}
	if e := vm.installGlobalEnv(frame, fn, fn.NumRegs); e != nil { // a top-level direct eval in indirect-eval code borrows the global env
		return value.Undefined, e
	}
	handlerBase := vm.handlerSP()
	res, rerr := vm.dispatch(frame, int(vm.fnRef(mid, 0)), int(fn.Entry), handlerBase)
	vm.setHandlerSP(handlerBase)
	return res, rerr
}

// ── direct eval ──────────────────────────────────────────────────────────────────
//
// A direct `eval(...)` (OpDirectEval, emitted for a bare eval call in an EnvResolved function) runs its
// source in the CALLER's environment: it is compiled in env-resolved mode (CompileEvalEnv — every name
// resolves through the Environment Record chain), its top-level var/function bindings are created in the
// caller's nearest function env, and its <main> runs on a fresh frame whose lexEnv/varEnv are BORROWED
// from the caller. So eval sees and extends the caller's function-local bindings — the whole point of
// the env-record substrate. A non-%eval% callee (a shadowing `eval`) is an ordinary call instead.

// directEvalCache caches compiled direct-eval artifacts by source — separate from evalCache, which holds
// the differently-compiled (indirect) form. A plain bounded map (cleared when full); add an
// LRU if real workloads churn distinct eval sources.
type directEvalKey struct {
	src    string
	strict bool // a direct eval in strict caller code compiles strict (and isolates its var env)
	// superPropOK / superCallOK / newTargetOK are the caller's static super / new.target context — part of
	// the key because the same source is a SyntaxError or not depending on it (`eval("super.x")` is legal
	// only in a method's eval; `eval("new.target")` only in a function's).
	superPropOK bool
	superCallOK bool
	newTargetOK bool
	// argsForbidden is the caller's field-initializer context: `eval("arguments")` is a SyntaxError there
	// but not in an ordinary function's eval, so it changes the compiled result and belongs in the key.
	argsForbidden bool
	// priv serializes the caller's visible private names (their mangled keys): the same source from two
	// classes' members resolves `#x` to different elements, so it compiles differently.
	priv string
	// disabled are the features the parse was without.
	disabled Feature
}

var (
	directEvalCacheMu sync.Mutex
	directEvalCache   = make(map[directEvalKey]*bytecode.Artifact, evalCacheMax)
)

func directEvalCacheGet(k directEvalKey) (*bytecode.Artifact, bool) {
	directEvalCacheMu.Lock()
	defer directEvalCacheMu.Unlock()
	a, ok := directEvalCache[k]
	return a, ok
}

func directEvalCachePut(k directEvalKey, art *bytecode.Artifact) {
	directEvalCacheMu.Lock()
	defer directEvalCacheMu.Unlock()
	if len(directEvalCache) >= evalCacheMax {
		directEvalCache = make(map[directEvalKey]*bytecode.Artifact, evalCacheMax)
	}
	directEvalCache[k] = art
}

// opDirectEval implements OpDirectEval: the registers from `base` are [this, callee, args...] (nargs
// args), the same layout as OpCall. A %eval% callee runs a direct eval; any other callee is an ordinary
// call (a shadowing local `eval`, or eval reassigned). cf is the RUNNING function's proto: its NumRegs
// locates the caller's `this`/lexEnv metadata slots, and its static context (strictness, super /
// new.target legality, the visible private names, the derived-`this` box register) is what the eval
// source compiles and runs against.
func (vm *VM) opDirectEval(frame mem.Ref, base, nargs uint16, cf *bytecode.FuncProto) (value.Value, error) {
	callee := vm.getReg(frame, base+1)
	if vm.evalFnRef == 0 || !callee.IsFunction() || callee.Ref() != vm.evalFnRef {
		this := vm.getReg(frame, base)
		args := make([]value.Value, nargs)
		for i := uint16(0); i < nargs; i++ {
			args[i] = vm.getReg(frame, base+2+i)
		}
		return vm.Call(callee, this, args)
	}
	if nargs == 0 {
		return value.Undefined, nil // eval() → undefined
	}
	return vm.runDirectEvalSrc(frame, vm.getReg(frame, base+2), cf)
}

// opDirectEvalSpread is opDirectEval for `eval(...spread)`: the argument list comes from the spread
// array R[base+2] (its first element is the eval source). A direct eval when the callee is %eval%,
// else an ordinary spread call.
func (vm *VM) opDirectEvalSpread(frame mem.Ref, base uint16, cf *bytecode.FuncProto) (value.Value, error) {
	callee := vm.getReg(frame, base+1)
	args := vm.arrayToValues(vm.getReg(frame, base+2))
	if vm.evalFnRef == 0 || !callee.IsFunction() || callee.Ref() != vm.evalFnRef {
		return vm.Call(callee, vm.getReg(frame, base), args)
	}
	if len(args) == 0 {
		return value.Undefined, nil // eval() → undefined
	}
	return vm.runDirectEvalSrc(frame, args[0], cf)
}

// frameEvalResolve marks a frame whose direct eval is checking and compiling its source: it is at
// the position of that check (bytecode.FuncProto.EvalPos).
const frameEvalResolve uint32 = 1 << 9

// runDirectEvalSrc runs a confirmed-%eval% direct eval of `src` (the first eval argument) in the
// caller's environment — shared by the static-args (opDirectEval) and spread (opDirectEvalSpread) paths.
func (vm *VM) runDirectEvalSrc(frame mem.Ref, src value.Value, cf *bytecode.FuncProto) (value.Value, error) {
	art, key, ok, err := vm.resolveDirectEval(frame, src, cf)
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return src, nil // eval of a non-string returns the argument unchanged
	}
	callerLex := vm.readLexEnv(frame, cf.NumRegs)
	callerThis := vm.readThis(frame, cf.NumRegs)
	// new.target / the running-function value resolve to the caller's (the compiler forced the caller's
	// metadata slots to be filled when the context allows them). new.target reads undefined for a plain
	// call or the constructor for `new`; the running function carries the [[HomeObject]] super.x needs.
	callerNewTarget := value.Undefined
	if cf.NewTargetOK {
		callerNewTarget = vm.readNewTarget(frame, cf.NumRegs)
	}
	callerFuncObj := value.Undefined
	if cf.SuperPropOK {
		callerFuncObj = vm.readFuncObj(frame, cf.NumRegs)
	}
	return vm.directEvalString(art, key, callerLex, callerThis, callerNewTarget, callerFuncObj, vm.thisOwnerFor(frame, cf), cf)
}

// resolveDirectEval is V8's ResolvePossiblyDirectEval for a direct eval of src made in frame, a call
// of its own before the eval's: the eval's code, compiled from src, or false when src is the eval's
// value. Its frames show frame at that call, and what it throws is thrown there.
func (vm *VM) resolveDirectEval(frame mem.Ref, src value.Value, cf *bytecode.FuncProto) (*bytecode.Artifact, directEvalKey, bool, error) {
	outer := vm.evalResolve
	vm.evalResolve = frame
	var art *bytecode.Artifact
	var key directEvalKey
	code, ok, err := vm.evalSourceOf(src)
	if err == nil && ok {
		art, key, err = vm.directEvalCode(code, cf)
	}
	vm.evalResolve = outer
	if te, isThrow := err.(*ThrownError); isThrow && !te.sited {
		te.inResolve = true
	}
	return art, key, ok, err
}

// ── the `this` binding a direct eval SHARES with its caller ──────────────────────
//
// GetThisEnvironment() from inside a direct eval walks the caller's Environment Record chain and finds
// the CALLER's function Environment Record, so `this` in the eval is not a copy of the caller's — it is
// the same binding. warp materialises that binding in the caller's FRAME (the `this` metadata slot, plus
// the derived-`this` box when the constructor exposes `this` to arrows), and gives the eval <main> its
// own frame seeded with the caller's value. Reading is therefore already right; MUTATING is not, and
// super() is the one operation that mutates it (SuperCall step 8, BindThisValue on thisER).
//
// evalThisOwner names the frame that really owns the binding, so an OpSuperCall executing on an eval
// <main>'s frame binds the derived constructor's `this` rather than a copy that dies with the eval. The
// discriminator is FRAME IDENTITY — superCall retargets exactly when the running frame is the eval
// <main>'s frame — which needs no new FuncProto flag and cannot be confused with a derived constructor
// that merely happens to be EnvResolved (one nested in a `with`, say).
type evalThisOwner struct {
	evalFrame mem.Ref             // the eval <main>'s frame; 0 when no direct eval is running
	frame     mem.Ref             // the frame that owns the shared `this` binding
	proto     *bytecode.FuncProto // that frame's function (for NumRegs / DerivedThisBoxReg)
}

// thisOwnerFor resolves which frame owns the `this` binding a direct eval called from (frame, cf) will
// share. Normally that is the caller itself; when the CALLER is itself a running eval <main> (eval in
// eval), the binding belongs to whatever frame that eval already shares, so the ownership passes
// through rather than stopping at the intermediate eval frame.
func (vm *VM) thisOwnerFor(frame mem.Ref, cf *bytecode.FuncProto) evalThisOwner {
	if vm.evalThis.evalFrame != 0 && vm.evalThis.evalFrame == frame {
		return vm.evalThis
	}
	return evalThisOwner{frame: frame, proto: cf}
}

// privNameKey serializes the visible private names into a stable string so the direct-eval cache keys
// on them: the same source from two different classes' members has different mangled keys and compiles
// to different artifacts. The names are already sorted by Source (compiler.visiblePrivateNames).
func privNameKey(names []bytecode.PrivateName) string {
	if len(names) == 0 {
		return ""
	}
	var b strings.Builder
	for _, pn := range names {
		b.WriteString(pn.Mangled) // embeds the per-compile class id + source name
		if pn.Method {            // a getter/setter/method #m compiles differently from a data-field #m
			b.WriteByte('M')
		} else {
			b.WriteByte('F')
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// directEvalCode compiles source in env-resolved mode (strict if the caller is strict), for a direct
// eval made in a frame of cf, and gives the key the compiled code is cached by.
func (vm *VM) directEvalCode(source string, cf *bytecode.FuncProto) (*bytecode.Artifact, directEvalKey, error) {
	callerStrict, superPropOK, superCallOK := cf.Strict, cf.SuperPropOK, cf.SuperCallOK
	newTargetOK, argsForbidden, privateNames := cf.NewTargetOK, cf.ArgumentsForbidden, cf.PrivateNames()
	key := directEvalKey{source, callerStrict, superPropOK, superCallOK, newTargetOK, argsForbidden, privNameKey(privateNames), vm.disabled}
	if art, ok := directEvalCacheGet(key); ok {
		return art, key, nil
	}
	// A direct eval parses with the caller's strictness (so `'use strict'; eval('var public')` throws)
	// and may reference an enclosing class's private names (ParseEval skips that check).
	prog, perr := parser.ParseEval("<eval>", source, callerStrict, vm.ParseOptions()...)
	if perr != nil {
		_, err := vm.throwCompileError(perr, 0, 0)
		return nil, key, err
	}
	art, cerr := compiler.CompileEvalEnv(prog, callerStrict, superPropOK, superCallOK, newTargetOK, argsForbidden, privateNames)
	if cerr != nil {
		_, err := vm.throwCompileError(cerr, 0, 0)
		return nil, key, err
	}
	directEvalCachePut(key, art)
	return art, key, nil
}

// directEvalString runs art, a direct eval's code (directEvalCode) cached by key, against the
// caller's environments. A STRICT eval gets its own variable environment (a fresh declarative env) so
// its var/function declarations are isolated; a sloppy eval hoists them into the caller's nearest
// function env. Either way its names resolve out through the caller's lexical chain.
func (vm *VM) directEvalString(art *bytecode.Artifact, key directEvalKey, callerLex, callerThis, callerNewTarget, callerFuncObj value.Value, thisOwner evalThisOwner, cf *bytecode.FuncProto) (value.Value, error) {
	// A DIRECT eval's <main> is env-resolved code (every name through the Environment Record chain)
	// running on a borrowed-env frame, which no lowered tier admits — so this unit stays bytecode-only,
	// exactly as before. Nothing here changes with the added-unit lowering.
	caller := vm.curMid
	mid, merr := vm.registerEvalModule(art, true, key) // deletable: eval code (GlobalVars empty → no global pre-create)
	if merr != nil {
		return value.Undefined, merr
	}
	vm.setOrigin(mid, unitOrigin{evalFrom: caller + 1})
	vm.perfBasicUnit(mid)
	lexEnv, varEnv := callerLex, callerLex
	// annexB is B.3.2.3's per-name verdict for the eval's block-function names, decided ONCE here (it
	// depends on the caller's env chain) and consulted twice: the binding creation below, and the
	// reached-position copy inside the eval body (envAssignVarEnv). Nil for every eval that declares none.
	var annexB map[uint32]bool
	if vm.modules[mid].art.Funcs[0].Strict {
		// Strict: a fresh declarative env is BOTH the lexical and variable environment — isolation.
		callerRef := uint32(0)
		if callerLex.IsEnv() {
			callerRef = callerLex.Ref()
		}
		isolated, eerr := vm.allocEnv(callerRef, 0, value.EnvFunction, 0, 0)
		if eerr != nil {
			return value.Undefined, eerr
		}
		lexEnv, varEnv = value.NewEnv(isolated), value.NewEnv(isolated)
		if err := vm.evalDeclInst(isolated, art, nil); err != nil { // strict code has no Annex-B names
			return value.Undefined, err
		}
	} else if fnEnv := vm.nearestFunctionEnv(callerLex); fnEnv != 0 {
		// Sloppy: EvalDeclarationInstantiation's early-error walk (callerLex → fnEnv) first — a `var`
		// that collides with an intervening binding (e.g. `arguments` in a parameter env, or a block
		// `let`) is a SyntaxError.
		names := append(append([]string{}, art.EvalVarNames...), art.EvalFuncNames...)
		if err := vm.evalDeclConflict(callerLex, fnEnv, names); err != nil {
			return value.Undefined, err
		}
		varEnv = value.NewEnv(fnEnv)
		annexB = vm.annexBEvalVerdict(callerLex, fnEnv, art.EvalAnnexBNames)
		if vm.envKind(fnEnv) == value.EnvGlobal {
			// A top-level direct eval: var/function declarations become configurable bindings on the global
			// object (CreateGlobalVar/FunctionBinding), exactly as indirect eval — but free names still
			// resolve out through callerLex (the program-scope block/with envs the gate pushes). The early
			// errors the conflict walk doesn't cover (a global lexical, CanDeclareGlobalFunction/Var) run here.
			if err := vm.checkEvalGlobalDeclNames(art.EvalFuncNames, art.EvalVarNames); err != nil {
				return value.Undefined, err
			}
			if err := vm.evalDeclInstGlobal(art, annexB); err != nil {
				return value.Undefined, err
			}
		} else if err := vm.evalDeclInst(fnEnv, art, annexB); err != nil {
			// Hoist var/function declarations into the caller's nearest function env.
			return value.Undefined, err
		}
	}
	// PerformEval: the eval's LexicalEnvironment is a fresh declarative env over the computed lexEnv, holding
	// the eval's own top-level let/const/class (published by the eval <main>'s OpEnvPublish). A nested function
	// in the eval resolves them through this env; var/function remain in varEnv (var-transparent). Empty when
	// the eval declares no lexicals (returns lexEnv unchanged).
	evalLex, lerr := vm.allocEvalLexEnv(mid, lexEnv)
	if lerr != nil {
		return value.Undefined, lerr
	}
	lexEnv = evalLex
	return vm.runDirectEval(mid, lexEnv, varEnv, callerThis, callerNewTarget, callerFuncObj, thisOwner, annexB)
}

// annexBEvalVerdict decides B.3.2.3 step 9.b.ii for each of the eval's block-function names: the answer
// to "bindingExists is false and fnDefinable is true", which gates the WHOLE Annex-B treatment — both the
// var binding created here and the reached-position copy in the eval body (spec step 7.b). The returned
// set holds the interned key of every name that passed; a name absent from it gets no binding and no copy,
// exactly as if the declaration were an ordinary block-scoped function.
//
// bindingExists (steps 1-4) is a walk from lexEnv OUTWARD to varEnv, exclusive: any Environment Record on
// that path that is NOT an Object Environment Record (a `with` is transparent here) and binds the name
// vetoes the treatment. That is why `function t(){ { let z=5; eval("{ function z(){} }") } return typeof z }`
// must read "undefined" — the block's `let z` is on the path, so no function-scope `z` is ever created.
// fnDefinable (steps 5-6) is the global-only half: a script-level let/const/class of the same name
// (HasLexicalDeclaration) or a global that cannot take a var (CanDeclareGlobalVar) also vetoes it, which
// is what keeps `let nZ = 5; with({}) eval("{ function nZ(){} }")` from overwriting the lexical binding.
func (vm *VM) annexBEvalVerdict(lexEnv value.Value, varRef uint32, names []string) map[uint32]bool {
	if len(names) == 0 {
		return nil
	}
	allowed := make(map[uint32]bool, len(names))
	for _, name := range names {
		keyRef, err := vm.internPropKey(name)
		if err != nil {
			continue
		}
		if vm.annexBBindingExists(lexEnv, varRef, keyRef) {
			continue
		}
		if vm.envKind(varRef) == value.EnvGlobal && (vm.hasGlobalLexical(name) || !vm.canDeclareGlobalVar(name)) {
			continue
		}
		allowed[keyRef] = true
	}
	return allowed
}

// annexBBindingExists is B.3.2.3 steps 9.b.ii.1-4: walk from lexEnv out to (but not including) varEnv and
// report whether any non-Object Environment Record on the way already binds the name.
func (vm *VM) annexBBindingExists(lexEnv value.Value, varRef, keyRef uint32) bool {
	if !lexEnv.IsEnv() {
		return false
	}
	for env := lexEnv.Ref(); env != 0 && env != varRef; env = vm.envParent(env) {
		if vm.envKind(env) == value.EnvObject { // a `with` env holds no declarations — step 4.a skips it
			continue
		}
		if vm.envHasBinding(env, keyRef) {
			return true
		}
	}
	return false
}

// evalDeclInst creates each of the eval's top-level var/function names in varEnv's dict (if absent), as
// undefined — the eval body's hoist/initializer then assigns them via OpSetEnvName. Annex B B.3.2.3's
// block-function names (EvalAnnexBNames) join them, but only those `annexB` says passed the step-9.b.ii
// veto (see annexBEvalVerdict): they too become var bindings of the caller's variable environment, and
// they are tested against the WHOLE record rather than just its dict — a name that is already a formal
// parameter or a hoisted var of the calling function keeps that binding (spec step 7.b.ii "If
// bindingExists is false"), and the reached-position copy writes through to it.
func (vm *VM) evalDeclInst(varEnv uint32, art *bytecode.Artifact, annexB map[uint32]bool) error {
	if len(art.EvalVarNames) == 0 && len(art.EvalFuncNames) == 0 && len(annexB) == 0 {
		return nil
	}
	dict, err := vm.envDict(varEnv)
	if err != nil {
		return err
	}
	const evalFlags = value.PropWritable | value.PropEnumerable | value.PropConfigurable
	for _, name := range append(append([]string{}, art.EvalVarNames...), art.EvalFuncNames...) {
		keyRef, kerr := vm.internPropKey(name)
		if kerr != nil {
			return kerr
		}
		if _, bound := vm.getProp(dict, keyRef); !bound {
			if derr := vm.defineOwnProp(dict, keyRef, value.Undefined, evalFlags); derr != nil {
				return derr
			}
		}
	}
	for _, name := range art.EvalAnnexBNames {
		keyRef, kerr := vm.internPropKey(name)
		if kerr != nil {
			return kerr
		}
		if !annexB[keyRef] { // step 9.b.ii vetoed this name — no binding, and no copy either
			continue
		}
		if !vm.envHasBinding(varEnv, keyRef) {
			if derr := vm.defineOwnProp(dict, keyRef, value.Undefined, evalFlags); derr != nil {
				return derr
			}
		}
	}
	return nil
}

// evalDeclInstGlobal instantiates a sloppy top-level direct eval's var/function declarations as
// configurable (deletable) bindings on the global object — EvalDeclarationInstantiation when the variable
// environment is the Global Environment Record. A function name gets a CreateGlobalFunctionBinding shell
// (writable/enumerable/configurable when the global is absent or already configurable, else its existing
// attributes are kept); its VALUE is assigned by the eval body's hoist (OpSetEnvName → putGlobal). A var
// name gets a CreateGlobalVarBinding (undefined, create-if-absent so a builtin / an earlier sibling / the
// just-created function binding is not clobbered). Early errors were checked by the caller (the equivalent
// of the indirect path's buildModule pre-create + body setGlobal hoist, for the direct compile shape).
func (vm *VM) evalDeclInstGlobal(art *bytecode.Artifact, annexB map[uint32]bool) error {
	const evalFlags = value.PropWritable | value.PropEnumerable | value.PropConfigurable
	g := vm.globalBacking()
	for _, name := range art.EvalFuncNames {
		keyRef, err := vm.internPropKey(name)
		if err != nil {
			return err
		}
		if _, _, flags, found := vm.ownEntry(g, keyRef); !found || flags&value.PropConfigurable != 0 {
			if derr := vm.defineOwnProp(g, keyRef, value.Undefined, evalFlags); derr != nil {
				return derr
			}
		}
	}
	for _, name := range art.EvalVarNames {
		keyRef, err := vm.internPropKey(name)
		if err != nil {
			return err
		}
		if _, _, _, found := vm.ownEntry(g, keyRef); !found {
			if derr := vm.defineOwnProp(g, keyRef, value.Undefined, evalFlags); derr != nil {
				return derr
			}
		}
	}
	// Annex B B.3.2.3's block-function names, which the caller kept out of the early-error check: at a
	// Global Environment Record the spec makes them CONDITIONAL rather than fatal (a global lexical of the
	// same name, a global that can't take a var, or an intervening binding on the lexEnv→varEnv path leaves
	// the name out of annexBEvalVerdict's set), so a vetoed name is skipped here instead of throwing.
	for _, name := range art.EvalAnnexBNames {
		keyRef, err := vm.internPropKey(name)
		if err != nil {
			return err
		}
		if !annexB[keyRef] {
			continue
		}
		if _, _, _, found := vm.ownEntry(g, keyRef); !found {
			if derr := vm.defineOwnProp(g, keyRef, value.Undefined, evalFlags); derr != nil {
				return derr
			}
		}
	}
	return nil
}

// allocEvalLexEnv allocates the eval's lexical Environment Record: a fresh declarative env over parent,
// sized by the eval <main>'s lexical EnvShape (its top-level let/const/class). The eval <main>'s
// OpEnvPublish then aliases each binding's box into its slots, so a nested function in the eval resolves
// them through the chain. Returns parent unchanged when the eval declares no top-level lexicals (shape 0).
// The shape field packs (mid, shapeIdx) so the cross-module env walk decodes the right module's names.
func (vm *VM) allocEvalLexEnv(mid int, parent value.Value) (value.Value, error) {
	shapeIdx := vm.modules[mid].art.Funcs[0].EnvShapeIdx
	if shapeIdx == 0 {
		return parent, nil
	}
	shapes := vm.modules[mid].envShapes
	if int(shapeIdx) >= len(shapes) {
		return parent, nil
	}
	parentRef := uint32(0)
	if parent.IsEnv() {
		parentRef = parent.Ref()
	}
	env, err := vm.allocEnv(parentRef, packShapeRef(uint32(mid), shapeIdx), value.EnvDeclarative, 0, uint32(len(shapes[shapeIdx].names)))
	if err != nil {
		return value.Undefined, err
	}
	return value.NewEnv(env), nil
}

// runDirectEval runs the eval module's <main> on a fresh frame whose lexEnv/varEnv are BORROWED from the
// caller (so the env-name ops resolve and extend the caller's bindings) — not freshly allocated as an
// ordinary env-mode call would. dispatch saves/restores the module state, so the caller resumes cleanly.
func (vm *VM) runDirectEval(mid int, lexEnv, varEnv, callerThis, callerNewTarget, callerFuncObj value.Value, thisOwner evalThisOwner, annexB map[uint32]bool) (value.Value, error) {
	fn := &vm.modules[mid].art.Funcs[0]
	frame, err := vm.pushFrame(frameSlots(fn))
	if err != nil {
		return value.Undefined, err
	}
	defer vm.mem.PopFrame(frame)
	// The eval body's Annex-B copies read this verdict (envAssignVarEnv). Saved/restored like the module
	// state around it: an eval <main> cannot suspend, so the only way another eval's verdict can become
	// current in between is a nested direct eval, which restores this one on its way out.
	savedAnnexB := vm.annexBEval
	vm.annexBEval = annexB
	defer func() { vm.annexBEval = savedAnnexB }()
	vm.writeThis(frame, fn.NumRegs, callerThis)
	// new.target / the running function resolve to the caller's; the eval <main> is env-mode so its frame
	// reserves both metadata slots. super.x in the eval reads [[HomeObject]] off callerFuncObj.
	vm.writeNewTarget(frame, fn.NumRegs, callerNewTarget)
	vm.writeFuncObj(frame, fn.NumRegs, callerFuncObj)
	vm.writeLexEnv(frame, fn.NumRegs, lexEnv)
	vm.writeVarEnv(frame, fn.NumRegs, varEnv)
	// Publish the shared `this` binding for the duration of THIS frame (see evalThisOwner): a super() the
	// eval executes must reach the caller's binding, not the copy seeded above. Saved and restored rather
	// than pushed on a stack — the nesting is exactly the Go call nesting, and thisOwnerFor already
	// resolved an eval-in-eval to the ultimate owner.
	thisOwner.evalFrame = frame
	savedOwner := vm.evalThis
	vm.evalThis = thisOwner
	defer func() { vm.evalThis = savedOwner }()
	handlerBase := vm.handlerSP()
	res, rerr := vm.dispatch(frame, int(vm.fnRef(mid, 0)), int(fn.Entry), handlerBase)
	vm.setHandlerSP(handlerBase)
	return res, rerr
}

// throwSyntaxError throws a JS SyntaxError carrying msg.
func (vm *VM) throwSyntaxError(msg string) (value.Value, error) {
	thrown, terr := vm.newError("SyntaxError", msg)
	if terr != nil {
		return value.Undefined, terr
	}
	return value.Undefined, &ThrownError{Value: thrown}
}

// throwCompileError throws the SyntaxError a failed parse or compile is, as V8 throws it: the first
// error's text, and where it is as the throw's Site, in the coordinates of a script whose source
// starts lineOffset lines and (on its first line) columnOffset columns into its resource.
func (vm *VM) throwCompileError(err error, lineOffset, columnOffset int) (value.Value, error) {
	msg, site := CompileErrorMessage(err, lineOffset, columnOffset)
	thrown, terr := vm.newError("SyntaxError", msg)
	if terr != nil {
		return value.Undefined, terr
	}
	return value.Undefined, &ThrownError{Value: thrown, Site: site}
}

// CompileErrorMessage is the message and site of the SyntaxError a parse or compile failing with err
// throws, as V8 reports it: the first error's text, and where it is, in the coordinates of a script
// whose source starts lineOffset lines and (on its first line) columnOffset columns into its
// resource; a nil site for an early error that records none.
func CompileErrorMessage(err error, lineOffset, columnOffset int) (string, *parser.Site) {
	msg, site := parser.SyntaxError(err)
	var early *compiler.EarlyError
	if errors.As(err, &early) {
		msg, site = early.Msg, parser.SiteAt(early.Name, early.Source, early.Pos, 0, early.End)
	}
	if site != nil {
		if site.Line == 1 {
			site.StartCol += columnOffset
			site.EndCol += columnOffset
		}
		site.Line += lineOffset
	}
	return msg, site
}

// CompileError is the error a host's compile failing with err throws: the SyntaxError, with its
// Site.
func (vm *VM) CompileError(err error) error { return vm.CompileErrorAt(err, 0, 0) }

// CompileErrorAt is CompileError for source that starts lineOffset lines and (on its first line)
// columnOffset columns into its resource: the Site is in the resource's coordinates.
func (vm *VM) CompileErrorAt(err error, lineOffset, columnOffset int) error {
	_, terr := vm.throwCompileError(err, lineOffset, columnOffset)
	return terr
}

// CompileScriptArtifact parses and compiles source as a Script, with no VM: the artifact can be run
// by any number of VMs (RunArtifact), each building its own module from it. name is the file name
// its stack frames report ("<anonymous>" when empty). A syntax or early error is returned as is. The
// unit is the eval cache's, as a named script's is, so compiling the same source again under the
// same name compiles nothing (V8's compilation cache). The parse is a VM's without the features
// disabled.
func CompileScriptArtifact(name, source string, disabled Feature) (*bytecode.Artifact, error) {
	key := evalCacheKey{src: source, name: name, disabled: disabled}
	if e, ok := evalCacheGet(key); ok {
		return e.art, nil
	}
	parseName := name
	if parseName == "" {
		parseName = "<anonymous>"
	}
	prog, err := parser.Parse(parseName, source, ParseOptionsWithout(disabled)...)
	if err != nil {
		return nil, err
	}
	a, err := compiler.Compile(prog)
	if err != nil {
		return nil, err
	}
	evalCachePut(key, &evalCacheEntry{art: a})
	return a, nil
}

// RunArtifact runs a Script artifact from CompileScriptArtifact against the global scope, as
// EvalScriptNamed runs source. key
// identifies the compiled unit, so running it again in this VM reuses the module it built.
func (vm *VM) RunArtifact(name string, art *bytecode.Artifact, key any) (value.Value, error) {
	return vm.RunArtifactFrom(art, key, ScriptOrigin{Name: name})
}

// RunArtifactFrom is RunArtifact for a unit compiled from origin.
func (vm *VM) RunArtifactFrom(art *bytecode.Artifact, key any, origin ScriptOrigin) (value.Value, error) {
	return vm.evalUnit(art, false, key, origin.Name, origin.unit())
}

// ScriptOrigin is V8's ScriptOrigin: the resource name a script's frames report, where its first
// character sits in that resource (0-based line and column offsets), and its [[HostDefined]], what
// the dynamic import hook is handed for an import() in its code.
type ScriptOrigin struct {
	Name                     string
	LineOffset, ColumnOffset int
	HostDefined              value.Value
	// Store is where the unit is kept and read back (V8's CachedData of the compile): the VM's
	// store (SetUnitCache) when nil.
	Store UnitCache
	// EagerCompile compiles as V8's ScriptCompiler::kEagerCompile does (parser.EagerCompile).
	EagerCompile bool
}

func (o ScriptOrigin) unit() unitOrigin {
	return unitOrigin{hostDefined: o.HostDefined, lineOffset: o.LineOffset, columnOffset: o.ColumnOffset, store: o.Store,
		eager: o.EagerCompile}
}

// inRealm runs f with the realm whose global is globalRef current, the current realm when globalRef
// is 0; ok is false when globalRef names no realm.
func (vm *VM) inRealm(globalRef uint32, f func() (value.Value, error)) (value.Value, bool, error) {
	if globalRef == 0 {
		res, err := f()
		return res, true, err
	}
	r, found := vm.realmsByGlobal[globalRef]
	if !found {
		return value.Undefined, false, nil
	}
	saved := vm.holdRealm()
	vm.loadRealm(r)
	res, err := f()
	vm.restoreRealm(&saved)
	return res, true, err
}

// RunScript runs src as global Script code from origin, in the realm whose global is globalRef (the
// current one when 0). ok is false when globalRef names no realm.
func (vm *VM) RunScript(globalRef uint32, src string, origin ScriptOrigin) (res value.Value, ok bool, err error) {
	return vm.inRealm(globalRef, func() (value.Value, error) {
		return vm.evalSourceNamed(origin.Name, src, false, origin.unit())
	})
}

// CompileFunction is V8's ScriptCompiler::CompileFunction: src compiled from origin as the body of a
// function of params, in the realm whose global is globalRef (the current one when 0), each object of
// exts a context extension whose properties the body sees as variables, the later ones shadowing the
// earlier. ok is false when globalRef names no realm.
func (vm *VM) CompileFunction(globalRef uint32, src string, origin ScriptOrigin, params []string, exts []value.Value) (res value.Value, ok bool, err error) {
	return vm.inRealm(globalRef, func() (value.Value, error) {
		u := origin.unit()
		u.wrapped, u.params, u.extensions = true, params, len(exts)
		fn, err := vm.evalSourceNamed(origin.Name, src, false, u)
		if err != nil || len(exts) == 0 {
			return fn, err
		}
		return vm.Call(fn, value.Undefined, exts)
	})
}
