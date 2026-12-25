package runtime

// A module is one loaded compiled unit: an immutable artifact plus the per-VM runtime state that
// makes it runnable: its resolved constant pool (constsRef/numConsts, in mem) and the scope object
// its top-level bindings live on. modules[0] is the main program; eval (eval.go) and ES-module
// import append more. The VM's art/constsRef/numConsts fields mirror the CURRENTLY executing module;
// useModule swaps them at a module boundary.
//
// A function value records a FLAT function id (fnRef below): one VM-wide index over every registered
// unit's FuncProto tables, whose owning module is vm.fnMid[id]. A call or return that crosses modules
// resolves the right code stream and constant pool through it, and it is the index the lowered
// tier's vcode/nativeFns/nativeOK and the machine-code fn table all use.

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// moduleStatus is a module's Link/Evaluate lifecycle stage (a subset of the spec's module state
// machine). Only modUnlinked (the zero value) and modEvaluated are acted on.
type moduleStatus uint8

const (
	modUnlinked moduleStatus = iota
	modLinking
	modLinked
	modEvaluating
	modEvaluated
	modErrored
)

type module struct {
	art *bytecode.Artifact
	// realm is the number of the realm the module's code belongs to, once realmKnown; dead is set
	// when that realm is collected, after which nothing runs or marks the module (realm_collect.go).
	realm            uint8
	realmKnown, dead bool
	// pins is the cells pinned for this module alone (pinOwned), unpinned when it dies.
	pins []uint32
	// placeholders are boxes for top-level bindings, by interned name, made for a namespace read
	// between the module's instantiation and the start of its body (V8 makes a module's bindings
	// when it instantiates the module). The prologue adopts them when it publishes its bindings.
	placeholders map[uint32]uint32
	// bodyStartAt caches bodyStart once bodyStartSet.
	bodyStartAt  int32
	bodyStartSet bool
	// resource is the name the embedder ran or registered the unit under (V8's ScriptOrigin
	// resource name), which its frames report: stored code keeps the name it was compiled under, and
	// runs under another. Empty when that is the compiled name.
	resource string
	// scriptID is the id of the script the unit is (V8's Script::Id), which its frames report.
	scriptID int
	// hostLine and hostColumn are where a host frame unit's frames are (hostFrameUnit), 0 for none.
	hostLine, hostColumn int
	// hostMethod is the key a host frame unit's function is installed under when that is not its name,
	// what V8 shows as a method call's "[as method]"; "" for none.
	hostMethod string
	// hostConstruct makes a host frame unit's frames a [[Construct]] of its function: "new name".
	hostConstruct bool
	// hostCallee names a host frame unit's frames by their function object, as V8 names a JS
	// function's frame (JSFunction::GetDebugName): its "name" when a script set one.
	hostCallee bool
	// names is what V8's FuncNameInferrer makes of art's functions (inferredName): nil until a stack
	// trace shows an unnamed one.
	names parser.Names
	// litPlans caches, per function, the object-literal template sites SvcNewObjectLit builds and
	// copies from (bytecode.LitTemplatePlans). Filled on a function's first literal miss.
	litPlans map[uint32][]bytecode.LitPlan
	// tries caches, per function, whether its code installs a try handler (OpPushHandler): 0 not yet
	// known, 1 no, 2 yes (vm.fnHasTry). Made on the first ask.
	tries []uint8
	// pureEntries caches, per generator, whether its entry segment is register loads, local boxes and
	// closures alone: 0 not yet known, 1 no, 2 yes (vm.pureEntry). Made on the first ask.
	pureEntries []uint8
	constsRef   uint32 // mem ref of this module's resolved TagConsts pool
	numConsts   uint32
	// icRef is this module's per-name property inline cache: a pinned TagInlineCache cell of
	// numConsts {ownIdx, protoToken, protoIdx, …, protoToken2, protoIdx2} entries (value.ICEntrySize),
	// indexed by a property name's const-pool index (OpGetProp operand C / OpSetProp operand B).
	// Two prototype-slot hits are cached (2-way), each token identity-compared to the receiver's live
	// proto, never dereferenced. The name+flags guard re-validates every probe, so a cold, stale, or
	// wrong-object entry cleanly misses. No traced refs, so the collector skips it.
	icRef uint32
	// sites is, per function, its count of property sites (VM.siteTables), and siteCells its table of
	// their own inline cache entries once it has linked (VM.siteTable), which its baseline code reads in
	// place of the per-name cell's. Nil when none runs baseline code.
	sites, siteCells []uint32
	// callSites is, per function, its call-site table (VM.callSiteTables): its CALL sites' caches of
	// their callee. Nil when none runs baseline code.
	callSites []uint32
	// gcacheRef is this module's free-global box cache (TagGlobalCache, published at
	// GlobalCacheConst): liveGen + one {boxRef, genSeen} entry per name-const. Probed by lowered
	// free-global reads/writes, recached by SvcResolveGlobal (vm.maybeCacheGlobal), invalidated by
	// vm.bumpGlobalGen. Layout + soundness in value.go's GCache* block.
	gcacheRef uint32
	scopeObj  uint32 // object this module's globals resolve against (the global object for main + eval)
	// path is this module's resolved specifier (the import resolver's key); "" for the main program
	// and eval units. It is the referrer a nested dynamic import resolves against. Both path and the
	// caches below stay zero for non-imported modules.
	path string
	// namespace is the Module Namespace exotic object a synchronous imported module evaluated to, and
	// evalPromise is a top-level-await module's evaluation promise; a re-import of the same path reuses
	// Evaluate state machine can carry both distinctly.
	namespace   value.Value
	evalPromise value.Value
	// topLevel is V8's [[TopLevelCapability]] of a module with top-level await, which Module::Evaluate
	// hands the host (topLevelPromise): undefined until it is first asked for.
	topLevel value.Value
	// deferredNs is the spec's [[DeferredNamespace]]: the DEFERRED Module Namespace exotic every
	// `import defer` / `import.defer` of this module shares. It is a different object from namespace
	// (GetModuleNamespace keys the cache on the phase), exists from the first deferred import, and
	// triggers evaluation on first touch. Rooted by markRoots alongside namespace.
	deferredNs value.Value
	// deferredFilled records that deferredNs has been populated with the module's exports. Distinct
	// from status modEvaluated, which a TLA module reaches when its body STARTS.
	deferredFilled bool
	// deps maps each of this module's requested specifiers to the module it resolved to (the spec's
	// GetImportedModule). Populated only by the defer phase's graph load (loadModuleGraph), for
	// ReadyForSyncExecution. Nil for a module that arrived by the ordinary evaluate-on-resolve path.
	deps map[string]int
	// explicit marks a record the host added and linked itself (AddModuleRecord): its requests
	// resolve only through deps. instantiated is its InstantiateModuleRecord having succeeded.
	explicit     bool
	instantiated bool
	// perfNamed is the unit's bytecode having been named in the perf map (perfBasicUnit).
	perfNamed bool
	// hostDefined is the unit's [[HostDefined]] (SetUnitHostDefined): what the dynamic import hook
	// is handed to tell referrers apart.
	hostDefined value.Value
	// evalSite is V8's eval origin for this unit's frames ("eval at f (file:1:2)"), "" for a unit no
	// eval or Function call made.
	evalSite string
	// evalFrom is the unit (mid+1) whose eval or Function call made this one; its import() reports
	// that unit as the referrer. 0 for none.
	evalFrom int
	// deferAsync is the extra pending async dependencies this module picked up from its own `import
	// defer` declarations: top-level-await modules under a deferred request, spliced into THIS
	// module's evaluation list (adoptAsyncDependencies). They are not in [[RequestedModules]], so
	// evalDeps cannot find them, but its dep-await loop must join them (see settleDeps).
	deferAsync []int
	// asyncDeps is the spec's [[PendingAsyncDependencies]] for this module, as module ids, COUNTED
	// ONCE and then frozen: InnerModuleEvaluation (16.2.1.5.3.1 step 11.d.iii.5) tallies it while
	// walking [[RequestedModules]]; afterwards completion reaches a module only OUTWARD through
	// [[AsyncParentModules]]. asyncDepsSet separates "not computed yet" from "computed, and empty".
	// Used only by moduleDepPending.
	asyncDeps    []int
	asyncDepsSet bool
	// evalError is the spec's [[EvaluationError]]: the value a SYNCHRONOUS module's top-level
	// evaluation threw, kept alongside status == modErrored so every later import re-throws THIS
	// value. Rooted by markRoots with namespace.
	evalError value.Value
	// metaObj is this module's lazily-created `import.meta` object (an ordinary null-prototype object,
	// the SAME object for every import.meta evaluation in the module). 0 until first referenced.
	metaObj uint32
	// status tracks the module's Link/Evaluate lifecycle. A re-entrant require seen at any status
	// before modEvaluated (a circular / self re-export) reads live bindings off scopeObj instead of
	// the not-yet-built namespace.
	status moduleStatus
	// deletable is CreateGlobalVarBinding's D flag for this unit: true for eval code, false for the
	// main program, a Script ($262.evalScript), and imported modules.
	deletable bool
	// envShapes is art.EnvShapes resolved per-VM: each shape's compile-time name indices interned to
	// canonical name refs (so a runtime by-name env walk compares refs). Indexed by a function's
	// FuncProto.EnvShapeIdx. Empty unless the program has a function-scoped direct eval.
	envShapes []resolvedEnvShape
	// envRef is this module's Module Environment Record (a TagEnv), allocated by the Link phase so
	// its top-level bindings (and live import aliases / namespace boxes) outlive <main>. GC-rooted
	// via markEnv in markRoots.
	envRef uint32
	// fnBase is this unit's first FLAT function id: local FuncProto index i is VM-wide id fnBase+i
	// (see fnRef). Assigned once at registerModule; vm.nat.Progs / nativeFns / nativeOK and the native
	// fn table are all indexed by that id.
	fnBase uint32
	// linked: every function of the unit has been offered to the baseline linker (aotLinkUnit).
	linked bool
	// lineStarts is art.Source's line-start offsets, built by the first stack trace that reports a
	// frame of this module (errorstack.go).
	lineStarts []int
	// u16Marks are art.Source's UTF-16 offsets at a rune boundary every u16MarkStride bytes (nil for
	// an all-ASCII source, whose byte offsets are its UTF-16 offsets), so a column is counted from
	// the nearest mark, not from its line's start: a minified bundle is one line long.
	u16Marks []u16Mark
	// lineOffset and columnOffset place the unit's source in its resource (ScriptOrigin): its first
	// line is resource line lineOffset+1, and its first line's columns move columnOffset right.
	lineOffset, columnOffset int
}

// resolvedEnvShape is an EnvShape with its name indices interned to per-VM name refs. The env-record
// machinery (OpEnvPublish populates slots from regs; OpGetEnvName/OpSetEnvName scan names for a
// match) reads this; the artifact's EnvShape is the immutable compile-time source.
type resolvedEnvShape struct {
	names []uint32 // per slot: interned name ref (matches internPropKey / a property entry's nameRef)
	attrs []uint8  // per slot: bytecode.EnvAttr* bits
	regs  []uint16 // per slot: the function register holding the binding's box
	kind  uint8
}

// shapeIdxBits splits a packed ENV-SHAPE reference: the low bits are the EnvShape index within a
// module, the high bits the module id (so ~4096 loaded units per VM). An env's shape field carries
// this packing so a cross-module env walk reaches the right module's resolved shape table.
//
// Function references are NOT packed this way (see fnRef); nothing indexes a flat table by shape id.
const (
	shapeIdxBits = 20
	shapeIdxMask = (1 << shapeIdxBits) - 1
)

func packShapeRef(mid, idx uint32) uint32 { return mid<<shapeIdxBits | idx }
func shapeRefMid(ref uint32) uint32       { return ref >> shapeIdxBits }
func shapeRefIdx(ref uint32) uint32       { return ref & shapeIdxMask }

// ── flat function references ────────────────────────────────────────────────────
//
// A JS function value's target is a FLAT function id: a single VM-wide index over the concatenated
// FuncProto tables of every registered unit, assigned at registerModule (module.fnBase + local
// index). Module 0's functions keep ids 0..len(Funcs)-1.
//
// Flat, not (module, index), because the LOWERED tier indexes one flat table by this number:
// vm.nat.Progs/nativeFns/nativeOK are index-parallel to it, and the direct-call stub bounds-checks the
// function cell's target against the fn table's entry count and jumps through table[target].
//
// The reverse map is vm.fnMid (flat id → owning module); the local index is ref-fnBase. A host
// function's target is a host-table index, so these apply only to FuncKindJS targets.

// fnRef is the flat function id of module mid's local function idx.
func (vm *VM) fnRef(mid int, idx uint32) uint32 { return vm.modules[mid].fnBase + idx }

// fnRefMid is the module that owns flat function id ref. Out-of-range ids answer module 0
// (the legacy .caller walk and the census probe feed it unvalidated values).
func (vm *VM) fnRefMid(ref uint32) uint32 {
	if int(ref) < len(vm.fnMid) {
		return vm.fnMid[ref]
	}
	return 0
}

// fnRefIdx is flat function id ref's index within its own module's FuncProto table.
func (vm *VM) fnRefIdx(ref uint32) uint32 { return ref - vm.modules[vm.fnRefMid(ref)].fnBase }

// protoRef resolves a flat function reference to its FuncProto in its module's artifact, independent
// of the currently selected module — the lookup the cross-module call/return/unwind paths use.
func (vm *VM) protoRef(ref uint32) *bytecode.FuncProto {
	m := vm.modules[vm.fnRefMid(ref)]
	return &m.art.Funcs[ref-m.fnBase]
}

// isSourceCallPC reports whether bytecode instruction pc of function ref is a call the SOURCE wrote
// (a call or construct, spread or not) -- as opposed to one the lowering synthesized, like the
// accessor-IC getter call, whose SourcePC is the property read it lowers.
//
// A BUILTIN FOLD's refusal call counts as a source call. `recv.m(args)` compiled to OpBuiltinFold
// only so the lowering could inline its fast path, and it has exactly a source call's shape:
// compile.foldSlowArm marshals the frame operands, calls, and copies the result pair to the join,
// and its exit is registered with an exit map like any OpCall. Excluding it left the lowered tiers
// with NO GC point in a loop whose allocation happens only through a fold site (the fast arm has no
// exit), so such a loop grew the arena to its cap and died with ErrOutOfMemory.
func (vm *VM) isSourceCallPC(ref, pc uint32) bool {
	m := vm.modules[vm.fnRefMid(ref)]
	fn := m.art.Funcs[ref-m.fnBase]
	off := int(fn.Entry) + int(pc)*bytecode.InstrSize
	if int(pc) >= int(fn.Length)/bytecode.InstrSize || off+bytecode.InstrSize > len(m.art.Code) {
		return false
	}
	switch op, _, _, _ := bytecode.DecodeAt(m.art.Code, off); op {
	case bytecode.OpCall, bytecode.OpCallSpread, bytecode.OpConstruct, bytecode.OpConstructSpread,
		bytecode.OpBuiltinFold, bytecode.OpRegExpLitTest, bytecode.OpRegExpLitExec, bytecode.OpRegExpLitSplit:
		return true
	}
	return false
}

// savedModule is a captured module selection, restored verbatim when a lowered activation that ran
// under ITS OWN module finishes. Restoring the fields directly (not useModule) reproduces the
// caller's state exactly.
type savedModule struct {
	mid            int
	art            *bytecode.Artifact
	consts, num, i uint32
}

// switchToFnModule makes the module that owns FLAT function id fnIdx current and returns the
// previous selection for restoreModule. Every lowered activation must run under its own module: the
// const pool the tier resolves operands through (and propKeyRef reads) is per unit. Cheap and
// allocation-free; a same-module call is two compares.
func (vm *VM) switchToFnModule(fnIdx uint32) savedModule {
	s := savedModule{vm.curMid, vm.art, vm.constsRef, vm.numConsts, vm.icRef}
	if mid := int(vm.fnRefMid(fnIdx)); mid != vm.curMid {
		vm.useModule(mid)
	}
	return s
}

// savedModule captures the current selection without changing it.
func (vm *VM) savedModule() savedModule {
	return savedModule{vm.curMid, vm.art, vm.constsRef, vm.numConsts, vm.icRef}
}

// useFnModule makes the module owning FLAT function id fnIdx current. Unlike switchToFnModule it
// saves nothing — the native driver brackets its whole loop once instead of per iteration.
func (vm *VM) useFnModule(fnIdx int) {
	if mid := int(vm.fnRefMid(uint32(fnIdx))); mid != vm.curMid {
		vm.useModule(mid)
	}
}

func (vm *VM) restoreModule(s savedModule) {
	vm.curMid, vm.art, vm.constsRef, vm.numConsts, vm.icRef = s.mid, s.art, s.consts, s.num, s.i
}

// useModule makes module mid the current one: art/constsRef/numConsts (which the dispatch loop and
// readConst/propName read) and curMid all point at it. Called only at module boundaries — dispatch
// entry/exit and a cross-module call/return — so a single-module run pays nothing.
func (vm *VM) useModule(mid int) {
	m := vm.modules[mid]
	vm.curMid = mid
	vm.art = m.art
	vm.constsRef = m.constsRef
	vm.numConsts = m.numConsts
	vm.icRef = m.icRef
}

// checkGlobalDeclarations implements the GlobalDeclarationInstantiation early errors a Script (the main
// program, indirect eval, or $262.evalScript) raises BEFORE any of its bindings are created. Per spec:
//   - a lexical name (let/const/class) that already has a lexical declaration, OR shadows a var-declared
//     or restricted global property, is a SyntaxError;
//   - a var/function name that already has a lexical declaration is a SyntaxError;
//   - a function over a non-configurable global property that is not a writable+enumerable data
//     property is a TypeError (CanDeclareGlobalFunction).
//
// In this VM a global var and the restricted seeds (undefined/NaN/Infinity) are exactly the
// NON-configurable own properties of the global object (a builtin stays configurable, so `let Array`
// is allowed), which collapses HasVarDeclaration ∪ HasRestrictedGlobalProperty into one check. Returns
// a *ThrownError to abort instantiation (so no bindings are created), or nil. NOT run for imported ES
// modules — their top-level lexicals are module-scoped, not global.
func (vm *VM) checkGlobalDeclarations(art *bytecode.Artifact) error {
	for _, name := range art.GlobalLexicals {
		if vm.hasGlobalLexical(name) || vm.nonConfigurableGlobal(name) {
			return vm.syntaxRedeclaration(name)
		}
	}
	for _, name := range art.GlobalVars {
		if vm.hasGlobalLexical(name) {
			return vm.syntaxRedeclaration(name)
		}
	}
	for _, name := range art.GlobalFuncs {
		if vm.hasGlobalLexical(name) {
			return vm.syntaxRedeclaration(name)
		}
		if !vm.canDeclareGlobalFunction(name) {
			return vm.throwType("Cannot declare global function '" + name + "': a conflicting non-configurable global property exists")
		}
	}
	return nil
}

// hasGlobalLexical reports HasLexicalDeclaration(name): an own binding on the global lexical record
// (which has a null prototype, so getProp finds only own bindings).
func (vm *VM) hasGlobalLexical(name string) bool {
	if vm.globalLexicalObj == 0 {
		return false
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return false
	}
	_, bound := vm.getProp(vm.globalLexicalObj, keyRef)
	return bound
}

// nonConfigurableGlobal reports whether the global object has a non-configurable own property name —
// i.e. HasVarDeclaration(name) ∪ HasRestrictedGlobalProperty(name) in this VM.
func (vm *VM) nonConfigurableGlobal(name string) bool {
	if vm.globalObj == 0 {
		return false
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return false
	}
	_, _, flags, found := vm.ownEntry(vm.globalBacking(), keyRef)
	return found && flags&value.PropConfigurable == 0
}

// checkEvalGlobalDeclarations implements EvalDeclarationInstantiation's early errors for INDIRECT
// (global) eval code: every top-level function declaration must be CanDeclareGlobalFunction and every
// var CanDeclareGlobalVar, checked BEFORE any binding is created — so when a later declaration is not
// definable (e.g. `function NaN(){}`), an earlier sibling (`var x` / `function x(){}`) does not leak as a
// global. Unlike a Script's GlobalDeclarationInstantiation, eval's top-level lexicals are eval-scoped (a
// throwaway record), so they are not checked against the global. Returns a TypeError to abort, or nil.
func (vm *VM) checkEvalGlobalDeclarations(art *bytecode.Artifact) error {
	// A STRICT eval instantiates its top-level var/function declarations in its OWN variable environment,
	// not the global one (a top-level strict eval takes the direct-eval path entirely), so none of the
	// global definability/redeclaration checks apply (`(0,eval)('"use strict"; var x')` is fine).
	if len(art.Funcs) > 0 && art.Funcs[0].Strict {
		return nil
	}
	return vm.checkEvalGlobalDeclNames(art.GlobalFuncs, art.GlobalVars)
}

// checkEvalGlobalDeclNames is the body of EvalDeclarationInstantiation's early-error check, taking the
// function and var name lists explicitly so both indirect eval (art.GlobalFuncs/Vars) and a top-level
// DIRECT eval whose variable environment is the Global Environment Record (art.EvalFuncNames/VarNames)
// share it. A var/function name that already has a global LEXICAL declaration (let/const/class) is a
// redeclaration SyntaxError — `let x; eval("var x")` throws (step 3.a.i); a function/var that is not
// CanDeclareGlobalFunction/Var is a TypeError. The caller guarantees this is sloppy (the strict path
// isolates into its own var env, so none of these global checks apply).
func (vm *VM) checkEvalGlobalDeclNames(funcNames, varNames []string) error {
	for _, name := range funcNames {
		if vm.hasGlobalLexical(name) {
			return vm.syntaxRedeclaration(name)
		}
		if !vm.canDeclareGlobalFunction(name) {
			return vm.throwType("Cannot declare global function '" + name + "': a conflicting non-configurable global property exists")
		}
	}
	for _, name := range varNames {
		if vm.hasGlobalLexical(name) {
			return vm.syntaxRedeclaration(name)
		}
		if !vm.canDeclareGlobalVar(name) {
			return vm.throwType("Cannot declare global variable '" + name + "'")
		}
	}
	return nil
}

// canDeclareGlobalVar implements CanDeclareGlobalVar(name): a var is declarable when the global already
// has it as an own property, or the global object is extensible (the usual case).
func (vm *VM) canDeclareGlobalVar(name string) bool {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return true
	}
	if _, _, _, found := vm.ownEntry(vm.globalBacking(), keyRef); found {
		return true
	}
	return vm.isExtensible(vm.globalBacking())
}

// canDeclareGlobalFunction implements CanDeclareGlobalFunction(name).
func (vm *VM) canDeclareGlobalFunction(name string) bool {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return true
	}
	_, _, flags, found := vm.ownEntry(vm.globalBacking(), keyRef)
	if !found {
		return vm.isExtensible(vm.globalBacking())
	}
	if flags&value.PropConfigurable != 0 {
		return true
	}
	if flags&value.PropAccessor != 0 {
		return false
	}
	return flags&value.PropWritable != 0 && flags&value.PropEnumerable != 0
}

func (vm *VM) syntaxRedeclaration(name string) error {
	_, err := vm.throwSyntaxError("Identifier '" + name + "' has already been declared")
	return err
}

// buildModule turns an artifact into a runnable module against scopeObj: it pre-creates the unit's
// script-level vars as undefined bindings on the scope (var hoisting, so a declared binding always
// exists — writes overwrite, reads hit, and each gets a stable box) and resolves its constant pool.
// deletable is CreateGlobalVarBinding's D flag: a Script's (main program / $262.evalScript) vars are
// non-configurable, while eval code's are configurable (deletable). It does NOT register the module.
func (vm *VM) buildModule(art *bytecode.Artifact, scopeObj uint32, deletable bool) (*module, error) {
	if art.Lang != bytecode.LangJS {
		return nil, fmt.Errorf("vm: a %v artifact is not JavaScript (docs/56)", art.Lang)
	}
	flags := uint32(value.PropWritable | value.PropEnumerable)
	if deletable {
		flags |= value.PropConfigurable
	}
	for _, name := range art.GlobalVars {
		keyRef, kerr := vm.internPropKey(name)
		if kerr != nil {
			return nil, kerr
		}
		if _, bound := vm.getProp(scopeObj, keyRef); !bound {
			// CreateGlobalVarBinding: a fresh `var` global is writable + enumerable; configurable only for
			// eval code (deletable). An already-present binding (a builtin, or an earlier declaration) is
			// left untouched — `var Object` keeps the builtin.
			if serr := vm.defineOwnProp(scopeObj, keyRef, value.Undefined, flags); serr != nil {
				return nil, serr
			}
		}
	}
	var pins []uint32
	vm.ownPins = &pins
	defer func() { vm.ownPins = nil }()
	constsRef, numConsts, gcacheRef, icCell, err := vm.buildConsts(art, scopeObj)
	if err != nil {
		return nil, err
	}
	shapes, err := vm.resolveEnvShapes(art)
	if err != nil {
		return nil, err
	}
	sites, err := vm.siteTables(art)
	if err != nil {
		return nil, err
	}
	callSites, err := vm.callSiteTables(art)
	if err != nil {
		return nil, err
	}
	return &module{art: art, constsRef: constsRef, numConsts: numConsts, icRef: uint32(icCell), gcacheRef: gcacheRef, scopeObj: scopeObj, deletable: deletable, envShapes: shapes, sites: sites, callSites: callSites, pins: pins}, nil
}

// resolveEnvShapes interns each EnvShape's compile-time name indices (into art.Strings) to canonical
// per-VM name refs, so the direct-eval env walk can compare refs. Returns nil for a program with no
// env shapes (every program today), keeping this inert.
func (vm *VM) resolveEnvShapes(art *bytecode.Artifact) ([]resolvedEnvShape, error) {
	if len(art.EnvShapes) == 0 {
		return nil, nil
	}
	out := make([]resolvedEnvShape, len(art.EnvShapes))
	for i, sh := range art.EnvShapes {
		names := make([]uint32, len(sh.Names))
		for j, si := range sh.Names {
			if int(si) >= len(art.Strings) {
				return nil, fmt.Errorf("vm: env shape #%d name index %d out of range (have %d strings)", i, si, len(art.Strings))
			}
			ref, err := vm.internPropKey(art.Strings[si])
			if err != nil {
				return nil, err
			}
			names[j] = ref
		}
		out[i] = resolvedEnvShape{names: names, attrs: sh.Attrs, regs: sh.Regs, kind: sh.Kind}
	}
	return out, nil
}

// RegisterMainModulePath records the resolved path of the top-level module (the program loaded via
// LoadProgram) in the path→module map, so a self-import — or a circular import that resolves back to it
// — reuses module 0 (mid-evaluation: its live bindings) instead of loading a duplicate instance. The
// host passes the same path its import resolver produces for this module. A no-op for a non-module
// program (no module record).
func (vm *VM) RegisterMainModulePath(path string) {
	if len(vm.modules) == 0 || vm.modules[0].art.ModuleRecord == nil {
		return
	}
	vm.modules[0].path = path
	vm.moduleByPath[path] = 0
}

// artifactLog, while RecordArtifacts has it on, receives the artifact of every module any VM registers.
var artifactLog struct {
	sync.Mutex
	on   atomic.Bool
	arts []*bytecode.Artifact
}

// RecordArtifacts starts recording the artifact of every module any VM registers, and returns the
// func that stops and returns them: the run go generate makes the baseline stencil table from
// (internal/baseline/gen).
func RecordArtifacts() (stop func() []*bytecode.Artifact) {
	artifactLog.Lock()
	artifactLog.arts = nil
	artifactLog.Unlock()
	artifactLog.on.Store(true)
	return func() []*bytecode.Artifact {
		artifactLog.on.Store(false)
		artifactLog.Lock()
		defer artifactLog.Unlock()
		arts := artifactLog.arts
		artifactLog.arts = nil
		return arts
	}
}

// registerModule appends m to the module table and returns its index (mid). It also claims m's block
// of FLAT function ids (fnBase … fnBase+len(Funcs)) and extends the index-parallel lowered-tier
// tables, so every registered function — whatever unit it came from — has a vcode/nativeFns/nativeOK
// slot and a native fn-table entry it can be published into. A unit that brought no visa code simply
// leaves nil vcode slots, which every lowered-tier admission test already treats as "bytecode only".
//
// curMid names the module whose art/constsRef/numConsts/icRef are loaded, and every module switch
// (useFnModule, switchToFnModule, the native driver's bracket) skips the reload when the target id
// already equals it. A VM with no module has curMid 0 and nothing loaded, so the FIRST module ever
// registered takes the id curMid already claims and must be loaded explicitly; otherwise a closure
// it made, called later from Go on the native tier, runs against no constant pool.
func (vm *VM) registerModule(m *module) int {
	if artifactLog.on.Load() {
		artifactLog.Lock()
		artifactLog.arts = append(artifactLog.arts, m.art)
		artifactLog.Unlock()
	}
	mid := len(vm.modules)
	m.fnBase = uint32(len(vm.fnMid))
	vm.scriptIDs++
	m.scriptID = vm.scriptIDs
	vm.modules = append(vm.modules, m)
	for range m.art.Funcs {
		vm.fnMid = append(vm.fnMid, uint32(mid))
	}
	vm.growFnTables()
	if mid == vm.curMid {
		vm.useModule(mid)
	}
	return mid
}

// growFnTables pads the per-function native table and hotness counters out to the registered
// function count.
func (vm *VM) growFnTables() {
	vm.nat.GrowTo(len(vm.fnMid))
	if vm.jit {
		vm.hot = append(vm.hot, make([]uint32, len(vm.fnMid)-len(vm.hot))...)
	}
}

// AbstractModuleSource (28.1, source-phase-imports): the [[ModuleSourceClassName]]-carrying intrinsic
// behind `import source` / `import.source(...)`'s ModuleSource objects. It is NOT a global property —
// the spec only exposes it through a real ModuleSource instance's [[Prototype]], or a host hook (here
// $262.AbstractModuleSource, for the test262 harness) — so installAbstractModuleSource mirrors
// installCtor's body without the DefineGlobal call.
//
// moduleSourceClassNameSlot is the private slot backing [[ModuleSourceClassName]] on a real
// ModuleSource instance — moduleSourceObject below is what stamps it. %AbstractModuleSource%.prototype
// itself, and every ordinary object, lack it, which is the common case the @@toStringTag getter's
// "return undefined" fallback (step 3) covers: a module source only exists where the HOST resolved a
// request to a module record that has one (ModuleRecord.SourceClass), never for the Source Text Module
// Records this engine compiles for itself.
const moduleSourceClassNameSlot = "\x00ModuleSourceClassName"

func (vm *VM) installAbstractModuleSource() error {
	proto, err := vm.newObject()
	if err != nil {
		return err
	}
	ctor, err := vm.DefineHostFunc(hostAbstractModuleSourceCtor)
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(ctor.Ref(), 0); err != nil {
		return err
	}
	if err := vm.setFuncName(ctor.Ref(), "AbstractModuleSource"); err != nil {
		return err
	}
	// A built-in constructor's `prototype` is non-writable, non-enumerable, non-configurable (flags 0);
	// only `constructor` on the prototype is writable+configurable — same shape as installCtor.
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return err
	}
	if err := vm.defineOwnProp(ctor.Ref(), protoKey, proto, 0); err != nil {
		return err
	}
	if err := vm.setProtoCtor(proto, ctor); err != nil {
		return err
	}
	if vm.symToStringTag != 0 {
		getter, gerr := vm.DefineHostFunc(hostAbstractModuleSourceToStringTagGet)
		if gerr != nil {
			return gerr
		}
		vm.markNonConstructor(getter)
		if err := vm.setFuncName(getter.Ref(), "get [Symbol.toStringTag]"); err != nil {
			return err
		}
		if err := vm.defineAccessor(proto.Ref(), vm.symToStringTag, getter, value.Undefined, value.PropConfigurable); err != nil {
			return err
		}
	}
	vm.abstractModuleSourceCtor = ctor
	vm.abstractModuleSourceProto = proto.Ref()
	return nil
}

// AbstractModuleSourceCtor returns the current realm's %AbstractModuleSource% — the intrinsic a host
// exposes through its own hook (test262's $262.AbstractModuleSource here).
func (vm *VM) AbstractModuleSourceCtor() value.Value { return vm.abstractModuleSourceCtor }

// hostAbstractModuleSourceCtor is `%AbstractModuleSource%()` / `new %AbstractModuleSource%()` —
// 28.1.1.1 step 1: unconditionally throw a TypeError, whether called or constructed.
func hostAbstractModuleSourceCtor(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return value.Undefined, vm.throwType("%AbstractModuleSource% cannot be called or constructed directly")
}

// hostAbstractModuleSourceToStringTagGet is the get %AbstractModuleSource%.prototype[@@toStringTag]
// accessor (28.3.3.2): undefined unless `this` is an object carrying a [[ModuleSourceClassName]]
// internal slot (a real ModuleSource instance), in which case that slot's value is returned.
func hostAbstractModuleSourceToStringTagGet(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	name, ok := vm.moduleSourceClassName(this)
	if !ok {
		return value.Undefined, nil
	}
	return vm.AllocString(name)
}

// moduleSourceObject is the [[ModuleSource]] of the module record resolved at `path`, created once and
// shared by every later request for the same record — `import source` twice, or an `import source`
// re-exported and read back through a namespace, all have to yield the identical object.
//
// class is that record's [[ModuleSourceClassName]] (ModuleRecord.SourceClass). An EMPTY class means
// the record has no module source at all — every module this engine compiles for itself is a Source
// Text Module Record, whose [[ModuleSource]] is defined to be empty — and the caller is expected to
// turn that into the error its own step demands (a SyntaxError at InitializeEnvironment, a
// ReferenceError at a namespace [[Get]]), so ok is false and nothing is cached.
//
// The instance is an ordinary object whose [[Prototype]] is %AbstractModuleSource%.prototype (a real
// host would interpose its own subclass prototype, e.g. WebAssembly.Module.prototype) carrying the
// [[ModuleSourceClassName]] slot the @@toStringTag getter reads. It is created in the CURRENT realm,
// which is also the realm that loaded the module, and kept in that realm's moduleSources.
func (vm *VM) moduleSourceObject(path, class string) (value.Value, bool, error) {
	if class == "" {
		return value.Undefined, false, nil
	}
	if src, ok := vm.moduleSources[path]; ok {
		return src, true, nil
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, false, err
	}
	if vm.abstractModuleSourceProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.abstractModuleSourceProto)
	}
	name, aerr := vm.AllocString(class)
	if aerr != nil {
		return value.Undefined, false, aerr
	}
	key, kerr := vm.internPropKey(moduleSourceClassNameSlot)
	if kerr != nil {
		return value.Undefined, false, kerr
	}
	if perr := vm.addPrivate(obj.Ref(), key, name); perr != nil {
		return value.Undefined, false, perr
	}
	vm.moduleSources[path] = obj
	return obj, true, nil
}

// moduleSourceClassName reads v's [[ModuleSourceClassName]] internal slot (present only on a real
// ModuleSource instance). ok is false for every other value, including
// %AbstractModuleSource%.prototype itself.
func (vm *VM) moduleSourceClassName(v value.Value) (name string, ok bool) {
	if !v.IsObjectLike() {
		return "", false
	}
	k, err := vm.internPropKey(moduleSourceClassNameSlot)
	if err != nil {
		return "", false
	}
	box, found := vm.privateEntry(v.Ref(), k)
	if !found {
		return "", false
	}
	nv := vm.readBox(box)
	if !nv.IsString() {
		return "", false
	}
	return vm.mem.ReadString(nv.Ref()), true
}
