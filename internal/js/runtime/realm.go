package runtime

// Realms ($262.createRealm / ShadowRealm substrate). A realm is its own global object plus its own
// complete set of intrinsics, distinct from every other realm's. Shared across realms (per spec):
// the well-known symbol cells, the Symbol.for registry, the property intern table, and interned
// private keys ([[ErrorData]] etc.). Because a constructed object's [[Prototype]] derives from
// newTarget.prototype and internal slots are tested via shared interned keys, a value built in one
// realm behaves correctly under another's intrinsics with no per-site realm threading.

import (
	"fmt"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// wellKnownSymbol returns the shared symbol cell for a well-known name, creating it on first use.
// Well-known symbols are shared by all realms (childRealm.Symbol.iterator === Symbol.iterator).
func (vm *VM) wellKnownSymbol(name string) (value.Value, error) {
	if vm.wellKnownSyms == nil {
		vm.wellKnownSyms = map[string]uint32{}
	}
	if ref := vm.wellKnownSyms[name]; ref != 0 {
		return value.NewSymbol(ref), nil
	}
	s, err := vm.newSymbol(value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	if d, derr := vm.AllocString("Symbol." + name); derr == nil {
		vm.writeU32(s.Ref(), value.SymDescOff, d.Ref())
	}
	vm.wellKnownSyms[name] = s.Ref()
	return s, nil
}

// realmFields is a snapshot of the per-realm intrinsic ref fields of the VM — everything that differs
// between realms (the global, all built-in prototypes/constructors). It deliberately excludes the
// shared state (well-known symbols, Symbol.for registry, intern table, private keys, the microtask
// queue, host-func table). loadRealm(realmFields{}) zeroes them so InstallBuiltins rebuilds a fresh set.
type realmFields struct {
	// realmID is the realm's number in its VM (HdrRealmID): 0 the main realm's, then one per
	// CreateRealm, realmNoDirect for every realm past the numbers.
	realmID                     uint8
	globalObj, globalLexicalObj uint32
	// %eval% is a per-realm intrinsic and OpDirectEval's "is this callee %eval%" test compares against
	// it, so it must be in the snapshot: a foreign realm's eval is not a candidate (13.3.6.1 step 6.a)
	// and degrades to an indirect eval (language/expressions/call/eval-realm-indirect.js).
	evalFnRef uint32

	// moduleByPath is the realm's module map, the modules it loaded by resolvedPath: a realm imports
	// its own instance of a module, as each V8 context does.
	// moduleSources is the [[ModuleSource]] of each of them that has one, kept apart from the map
	// because a source-phase request must not link or evaluate the target. hostSlot is what the
	// host keeps for the realm (RealmHostSlot). The three are made with the realm and never
	// replaced, so every copy of the fields shares them.
	moduleByPath  map[string]int
	moduleSources map[string]value.Value
	hostSlot      *any

	objectProto, arrayProto, funcProto, numberProto, stringProto, boolProto uint32
	objectRoot                                                              uint32
	resultShapes                                                            [value.ResultLayouts]uint32
	arrayIntrinsicCtor, regexpIntrinsicCtor                                 uint32
	errProtos                                                               map[string]uint32

	generatorProto, arrayIterProto, stringIterProto, iteratorProto, iterHelperProto uint32
	symbolProto                                                                     uint32
	bigintProto, mapProto, setProto, mapIterProto, setIterProto                     uint32

	arrayBufferProto, sharedArrayBufferProto, dataViewProto                                                                                                                                                               uint32
	dataViewCtor                                                                                                                                                                                                          value.Value
	dateProto, regexpProto, regexpStringIterProto, localeProto, numberFormatProto, dateTimeFormatProto, listFormatProto, pluralRulesProto, collatorProto, relativeTimeFormatProto, displayNamesProto, durationFormatProto uint32
	segmenterProto, segmentsProto, segmentIterProto                                                                                                                                                                       uint32
	localeCtor, numberFormatCtor, dateTimeFormatCtor, listFormatCtor, pluralRulesCtor, collatorCtor, relativeTimeFormatCtor, displayNamesCtor, durationFormatCtor, segmenterCtor                                          value.Value
	intlFallbackSym                                                                                                                                                                                                       uint32 // %Intl%.[[FallbackSymbol]] — a distinct symbol in each realm
	typedArrayCtor, typedArrayProto                                                                                                                                                                                       uint32
	taProtos, taCtors                                                                                                                                                                                                     [value.TAKindCount]uint32

	promiseProto                                                               uint32
	promiseCtor, promiseResolveFn, promiseRejectFn, promiseAggFn, promiseAnyFn value.Value
	throwTypeErrorFn                                                           value.Value
	capabilityExecutorFn                                                       value.Value
	asyncFromSyncProto                                                         uint32
	asyncFromSyncUnwrapFn, asyncFromSyncCloseRejectFn                          value.Value
	disposableStackProto, asyncDisposableStackProto                            uint32
	asyncDisposeContinueFn                                                     value.Value
	boundHosts                                                                 [numBoundHosts]value.Value
	consoleTarget, consoleRun                                                  value.Value
	asyncGenProto, asyncIteratorProto                                          uint32
	genFuncProto, asyncFuncProto, asyncGenFuncProto                            uint32
	abstractModuleSourceCtor                                                   value.Value
	abstractModuleSourceProto                                                  uint32

	// Intrinsics the engine holds outside the prototype/constructor fields above: identities a
	// builtin checks (%Object% for subclass detection, %Iterator%, %Array.prototype.values% for an
	// Arguments object's @@iterator), prototypes nothing names (%WrapForValidIteratorPrototype%,
	// the Temporal ones), and continuations a builtin binds (Array.fromAsync, @@asyncDispose).
	// Each realm has its own, so each must be in the snapshot.
	iteratorCtor, objectCtor, wrapForValidIterProto                 uint32
	arrayValuesFn                                                   value.Value
	temporalProtos, temporalCtors                                   [8]uint32
	fromAsyncFulfillFn, fromAsyncRejectFn, asyncIterDisposeUnwrapFn value.Value
	legacyCallerGet, legacyArgumentsGet                             value.Value
	legacyCallerAcc, legacyArgumentsAcc                             uint32 // pinned accessor cells over the two getters (built with them, at installThrowTypeError)
	arrayIterNextFn                                                 uint32
	stringCtorRef, numberCtorRef                                    uint32
	arrayMapRef, arrayReduceRef, arrayCtorFold, arraySpeciesGetter  uint32
	arrayMethodFns                                                  [bytecode.NumArrayMethods]uint32
	generatorMethods                                                [3]uint32 // %GeneratorPrototype%'s next, throw, return, by resume mode

	// The fold / guard IDENTITY TABLES: what a fold compares a callee or a receiver's holder against
	// before it runs a builtin's body inline. They are this realm's builtins only: an inline body runs
	// in the realm of the code it was lowered into, so it may stand in only for that realm's function.
	// A module's const pool carries the copy of the realm its code belongs to (buildConsts reads the
	// running realm's; InstallBuiltins patches module 0 only when module 0 is the realm it builds).
	mathMethodRefs      [value.MathTableSlots]uint32
	predMethodRefs      [value.PredTableSlots]uint32
	pushMethodRefs      [value.PushTableSlots]uint32
	forOfMethodRefs     [value.ForOfTableSlots]uint32
	forOfMapProbes      [2]uint32
	forOfSetProbes      [3]uint32
	foldMethodRefs      []uint32 // rebuilt (never mutated in place) by each realm's installFoldTable
	methodGuardRefs     []uint32 // likewise, by installMethodGuardTable
	reGuardRefs         []uint32 // likewise, by installRegExpGuardTable
	promiseResolveArmed bool     // Promise.resolve has its kernel (promiseResolveKernel)
	promiseCtorArmed    bool     // %Promise% has its constructing kernel (promiseCtorKernel)
	promiseFinallyArmed bool     // Promise.prototype.finally has its kernel (promiseFinallyKernel)
	// finallyDrain is the machine-code drain's finally data (promiseFinallyKernel), an array whose
	// elements are jitcore.DrainState.FinData; undefined until finally's first call in Go.
	finallyDrain value.Value

	// realmProtoMirrorRef is the realm's pinned TagRealmProtos cell: its primitive wrapper prototypes
	// by value kind and the arguments-object birth's keys and functions, which its modules publish at
	// RealmProtoTableConst and HdrRealmProtos names while it runs. Untraced: every slot mirrors a field
	// of the realm (or the VM) that markRoots or markRealm marks. Made with the realm's first module or
	// its creation (ensureRealmProtoMirror), and never replaced.
	realmProtoMirrorRef uint32

	// reLast is the realm's last regexp match, which RegExp's legacy static properties read
	// (regexp_legacy.go). The copies of these fields share it through the pointer. Its subject
	// String, when it holds one, is marked with the realm.
	reLast *reLastMatch
}

func (vm *VM) saveRealm() realmFields { return vm.realmFields }

// newRealmFields are the fields of a realm numbered id before InstallBuiltins fills them: its own
// module map and host slot, all else zero.
func newRealmFields(id uint8) *realmFields {
	return &realmFields{realmID: id, moduleByPath: map[string]int{}, moduleSources: map[string]value.Value{}, hostSlot: new(any)}
}

// RealmHostSlot is the running realm's slot for the host's own per-realm state, which goes with the
// realm when it is collected.
func (vm *VM) RealmHostSlot() *any { return vm.hostSlot }

// forgetModulePaths empties every realm's module map, for a reload that drops the module table.
func (vm *VM) forgetModulePaths() {
	clear(vm.moduleByPath)
	clear(vm.moduleSources)
	for _, r := range vm.realmsByGlobal {
		clear(r.moduleByPath)
		clear(r.moduleSources)
	}
}

// loadRealm makes r the running realm: its fields, and the machine-visible header words that mirror
// them, the ones the realm table keeps (saveRealmEntry) stored for the realm it leaves and the one it
// enters. A registered realm is loaded from its record, which is newer than any snapshot r saved.
func (vm *VM) loadRealm(r *realmFields) {
	vm.saveRealmEntry()
	vm.storeRealm()
	if rec := vm.realmRecord(r.realmID, r.globalObj); rec != nil {
		r = rec
	}
	vm.realmFields = *r
	vm.mem.WriteUint8(mem.HdrRealmID, r.realmID)
	vm.publishPromiseProto()
	vm.publishRealmHeader()
	vm.saveRealmEntry()
}

// The realm table (vm.realmTab, mem.HdrRealmTab) is what the call kernel switches realms with: an
// entry of realmTabEntry bytes per realm number below realmNoDirect, the header words realmTabWords
// that are the realm's while it runs, in that order, and then a word that is 1 once they are stored,
// with HdrPromiseProto in its high half. A switch, Go's (loadRealm) or the kernel's, stores the running
// realm's words in its entry and loads the other's; the kernel's marks the callee's call record
// (jitcore.RealmReturnBit) with the caller's realm, whose return stub switches back. A protector
// that trips or promise hooks dropping the native then of a realm not running clear every entry's
// HdrPromiseProto (dropRealmPromiseProtos).
var realmTabWords = [...]mem.Ref{mem.HdrObjectProto, mem.HdrArrayProto, mem.HdrFunctionProto,
	mem.HdrLegacyCallerAcc, mem.HdrLegacyArgsAcc, mem.HdrGlobalThisPayload, mem.HdrRealmProtos}

const realmTabEntry = 64

// saveRealmEntry stores the running realm's header words in its realm table entry.
func (vm *VM) saveRealmEntry() {
	if vm.realmTab == 0 || vm.realmID == realmNoDirect || vm.mem.ReadUint8(mem.HdrRealmID) != vm.realmID {
		return
	}
	e := mem.Ref(vm.realmTab) + mem.CellHeaderSize + mem.Ref(vm.realmID)*realmTabEntry
	for i, w := range realmTabWords {
		vm.mem.WriteUint64(e+mem.Ref(8*i), vm.mem.ReadUint64(w))
	}
	vm.mem.WriteUint64(e+8*mem.Ref(len(realmTabWords)), 1|uint64(vm.mem.ReadUint32(mem.HdrPromiseProto))<<32)
}

// dropRealmPromiseProtos clears HdrPromiseProto in every realm table entry, for a protector or the
// promise hooks that changed what any realm's may be; an entry gets its realm's again when that realm
// next leaves the header.
func (vm *VM) dropRealmPromiseProtos() {
	if vm.realmTab == 0 {
		return
	}
	for id := range mem.Ref(realmNoDirect) {
		w := mem.Ref(vm.realmTab) + mem.CellHeaderSize + id*realmTabEntry + 8*mem.Ref(len(realmTabWords))
		vm.mem.WriteUint64(w, vm.mem.ReadUint64(w)&0xFFFFFFFF)
	}
}

// realmRecord is the record of the realm numbered id whose global is global, nil for one not
// registered: no second realm yet, or CreateRealm is still building it.
func (vm *VM) realmRecord(id uint8, global uint32) *realmFields {
	if vm.realmsByGlobal == nil {
		return nil
	}
	if id == realmNoDirect {
		return vm.realmsByGlobal[global]
	}
	return vm.realmRecs[id]
}

// storeRealm writes the running realm's fields back to its record, which is what the collector marks
// while the realm does not run and what the next switch to it loads: Go makes some of them after
// CreateRealm registered it (finallyDrain among them).
func (vm *VM) storeRealm() {
	if rec := vm.realmRecord(vm.realmID, vm.globalObj); rec != nil {
		*rec = vm.realmFields
	}
}

// adoptKernelRealm makes the realm the call kernel or a return stub switched the header to
// (mem.HdrRealmID) the running one for Go too, as machine code comes back to Go.
func (vm *VM) adoptKernelRealm() {
	vm.storeRealm()
	vm.realmFields = *vm.realmRecs[vm.mem.ReadUint8(mem.HdrRealmID)]
	vm.publishPromiseProto()
	vm.publishRealmHeader()
	vm.saveRealmEntry()
}

// adoptFnRealm makes flat function idx's realm the running one when Go resumes its code past a frame
// the call kernel entered in another realm (a return or a throw Go delivers), whose return stub would
// have switched back.
func (vm *VM) adoptFnRealm(idx int) {
	if vm.realmTab == 0 {
		return
	}
	rid, ok := vm.nat.TabRealm(idx)
	if !ok || rid == vm.realmID || vm.realmRecs[rid] == nil {
		return
	}
	vm.loadRealm(vm.realmRecs[rid])
}

// adoptRealmAt makes realm rid, the one a Go entry into machine code ran under, the running one again
// after a throw out of code that the call kernel switched realms in.
func (vm *VM) adoptRealmAt(rid uint8) {
	if rid == vm.realmID || vm.realmRecs[rid] == nil {
		return
	}
	vm.loadRealm(vm.realmRecs[rid])
}

// ensureRealmProtoMirror makes the running realm's wrapper-prototype mirror cell when it has none,
// published at HdrRealmProtos, and fills it.
func (vm *VM) ensureRealmProtoMirror() error {
	if vm.realmProtoMirrorRef == 0 {
		cell, err := vm.mem.Alloc(value.TagRealmProtos, value.RealmProtoCellSize)
		if err != nil {
			return err
		}
		vm.mem.Pin(cell)
		vm.realmProtoMirrorRef = uint32(cell)
		vm.mem.WriteUint64(mem.HdrRealmProtos, uint64(cell)|uint64(vm.lengthKey)<<32)
	}
	vm.publishRealmProtos()
	return nil
}

// publishFunctionProtos publishes %Function.prototype% and %AsyncFunction.prototype% in the
// machine-visible header word the inline function births read (mem.HdrFunctionProto and its high half,
// mem.HdrAsyncFunctionProto).
func (vm *VM) publishFunctionProtos() {
	vm.mem.WriteUint64(mem.HdrFunctionProto, uint64(vm.funcProto)|uint64(vm.asyncFuncProto)<<32)
}

// publishRealmHeader re-publishes the ACTIVE realm's built-in prototypes into the machine-visible arena
// header. These three words are the only copy the lowered tiers read: an inline bump-allocated
// object / array / function stamps its [[Prototype]] straight from HdrObjectProto / HdrArrayProto /
// HdrFunctionProto (lowerNewObject, lowerNewArray, lower_func.go's fn birth). The mirror belongs in
// loadRealm next to the Go fields, not at the one-time install. A zero (CreateRealm loads a zeroed
// realmFields before InstallBuiltins) is the inline allocators' "not installed, take the service"
// sentinel.
//
// HdrGlobalThis{Kind,Payload} is the global object the call kernels bind a sloppy callee's undefined
// or null this to (OrdinaryCallBindThis, 10.2.1.2 step 5): the kernels enter only a callee of the
// running realm, so it is the running realm's.
func (vm *VM) publishRealmHeader() {
	if vm.globalObj != 0 {
		vm.mem.WriteUint64(mem.HdrGlobalThisPayload, uint64(vm.globalObj))
	}
	vm.publishObjectProto()
	vm.mem.WriteUint64(mem.HdrArrayProto, uint64(vm.arrayProto))
	vm.publishFunctionProtos()
	// The realm's two shared caller/arguments accessor cells, which the lowered sloppy-function birth
	// stamps into every function it makes. Each realm builds its own; a 0 routes that birth to the service.
	vm.mem.WriteUint64(mem.HdrLegacyCallerAcc, uint64(vm.legacyCallerAcc))
	vm.mem.WriteUint64(mem.HdrLegacyArgsAcc, uint64(vm.legacyArgumentsAcc))
	// The primitive wrapper prototypes the lowered primitive-holder property IC resolves through
	// (%String/Number/Boolean/Symbol/BigInt.prototype%) live in the realm's own cell rather than these
	// header words (mem stays JS-agnostic and its null zone is full); the switch names it.
	vm.mem.WriteUint32(mem.HdrRealmProtos, vm.realmProtoMirrorRef)
}

// CreateRealm builds a fresh realm — a new global with its own intrinsics, sharing the well-known
// symbols / Symbol registry / intern table — and returns its global object. The caller's realm is
// left current. Runs inside a host call (GC suppressed), so the half-built realm is never collected.
// The realm made lives as an object does: a Go caller keeping the global must root it.
func (vm *VM) CreateRealm() (value.Value, error) {
	if err := vm.ensureRealmTab(); err != nil {
		return value.Undefined, err
	}
	saved := vm.saveRealm()
	anchors := len(vm.forOfAnchors)
	id := realmNoDirect
	if n := len(vm.realmFreeIDs); n > 0 {
		id, vm.realmFreeIDs = vm.realmFreeIDs[n-1], vm.realmFreeIDs[:n-1]
	} else if vm.realms < realmNoDirect-1 {
		vm.realms++
		id = vm.realms
	}
	vm.loadRealm(newRealmFields(id)) // zero the per-realm intrinsics so InstallBuiltins rebuilds a fresh set
	if err := vm.InstallBuiltins(); err != nil {
		// A half-built realm is not registered, so nothing roots it: its latch anchors must go too, or
		// a latch would write flag bits into whatever later reuses those cells.
		vm.forOfAnchors = vm.forOfAnchors[:anchors]
		vm.loadRealm(&saved)
		vm.giveBackRealmID(id)
		return value.Undefined, err
	}
	if err := vm.ensureRealmProtoMirror(); err != nil {
		vm.forOfAnchors = vm.forOfAnchors[:anchors]
		vm.loadRealm(&saved)
		vm.giveBackRealmID(id)
		return value.Undefined, err
	}
	created := vm.saveRealm()
	vm.loadRealm(&saved) // restore the caller's realm
	if vm.realmsByGlobal == nil {
		vm.realmsByGlobal = map[uint32]*realmFields{}
	}
	if vm.realmByFuncProto == nil {
		vm.realmByFuncProto = map[uint32]uint32{}
	}
	if saved.globalObj != 0 { // register the caller realm too, so a wrapped call back into it switches correctly
		if vm.realmsByGlobal[saved.globalObj] == nil {
			vm.realmsByGlobal[saved.globalObj] = &saved
			vm.registerRealmRec(&saved)
		}
		vm.registerFuncProtos(vm.realmFields)
	}
	vm.realmsByGlobal[created.globalObj] = &created
	vm.registerRealmRec(&created)
	vm.registerFuncProtos(created)
	return value.NewObject(created.globalObj), nil
}

// registerRealmRec records r as its realm number's record, for a numbered realm only: the realms past
// the numbers share realmNoDirect, and nothing switches to them by number.
func (vm *VM) registerRealmRec(r *realmFields) {
	if r.realmID != realmNoDirect {
		vm.realmRecs[r.realmID] = r
	}
}

// ensureRealmTab makes the realm table (realmTab) and the records by number, and the running realm's
// wrapper-prototype mirror, ahead of the first realm CreateRealm makes.
func (vm *VM) ensureRealmTab() error {
	if vm.realmTab != 0 {
		return nil
	}
	if err := vm.ensureRealmProtoMirror(); err != nil {
		return err
	}
	cell, err := vm.mem.Alloc(value.TagRealmProtos, uint32(realmNoDirect)*realmTabEntry)
	if err != nil {
		return err
	}
	vm.mem.Pin(cell)
	clear(vm.mem.Bytes()[int(cell)+mem.CellHeaderSize:][:int(realmNoDirect)*realmTabEntry])
	vm.realmTab = uint32(cell)
	vm.realmRecs = make([]*realmFields, int(realmNoDirect)+1)
	vm.mem.WriteUint32(mem.HdrRealmTab, vm.realmTab)
	return nil
}

// realmNoDirect is the realm number of every realm past the first 254 others: the call stub never
// enters a callee of it, so a call into one switches realms through the driver.
const realmNoDirect uint8 = 255

// stampHostRealm records the running realm as host function cell's [[Realm]]
// (value.FuncFlagRealmShift).
func (vm *VM) stampHostRealm(cell uint32) {
	if vm.realmID == realmNoDirect {
		return
	}
	vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)|uint32(vm.realmID+1)<<value.FuncFlagRealmShift)
}

// sameRealmHost reports whether fn is a host function made in the running realm, which a call
// enters with no switch.
func (vm *VM) sameRealmHost(fn value.Value) bool {
	if !fn.IsFunction() || vm.realmID == realmNoDirect {
		return false
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost {
		return false
	}
	return vm.sameRealmHostCell(cell)
}

// sameRealmHostCell is sameRealmHost for a host function's own function cell.
func (vm *VM) sameRealmHostCell(cell uint32) bool {
	return vm.realmID != realmNoDirect && vm.readU32(cell, value.FuncFlagsOff)>>value.FuncFlagRealmShift&0xFF == uint32(vm.realmID)+1
}

// realmIDOf is the realm number of module m's functions: its scope's realm's, the main realm's while
// no other exists, and realmNoDirect for a scope no realm owns.
func (vm *VM) realmIDOf(m *module) uint8 {
	if vm.realmsByGlobal == nil {
		return 0
	}
	if rf, ok := vm.realmsByGlobal[m.scopeObj]; ok {
		return rf.realmID
	}
	return realmNoDirect
}

// installConstSlot is the address of module 0's const slot idx(art), for InstallBuiltins to patch an
// intrinsic into, and ok=false unless module 0's code belongs to the realm being installed (its scope
// object is that realm's global). buildConsts runs for the main program before InstallBuiltins, so
// its identity slots are born zero and the install patches them; a module built later reads the
// running realm's live values and needs no patch. A second realm's install must not touch module 0,
// or the main realm's folds would compare callees against the other realm's functions.
func (vm *VM) installConstSlot(idx func(*bytecode.Artifact) int) (mem.Ref, bool) {
	if len(vm.modules) == 0 {
		return 0, false
	}
	m := vm.modules[0]
	if m.constsRef == 0 || m.art == nil || m.scopeObj == 0 || m.scopeObj != vm.globalObj {
		return 0, false
	}
	i := idx(m.art)
	if i < 0 || uint32(i) >= m.numConsts {
		return 0, false
	}
	return vm.mainConstBodyRef() + mem.Ref(i)*mem.SlotSize, true
}

// installTableCell is installConstSlot for a slot holding a table cell: the cell's ref, or 0.
func (vm *VM) installTableCell(idx func(*bytecode.Artifact) int) mem.Ref {
	slot, ok := vm.installConstSlot(idx)
	if !ok {
		return 0
	}
	return mem.Ref(value.FromPair(vm.mem.ReadSlot(slot)).Ref())
}

// registerFuncProtos indexes a realm by every function-kind prototype its function objects can carry
// (ordinary, generator, async, async generator), so getFunctionRealm's "whose %...Function.prototype%
// is my [[Prototype]]" test recognises all four kinds (see
// language/expressions/generators/eval-body-proto-realm.js). A family not built yet contributes 0,
// which is skipped.
func (vm *VM) registerFuncProtos(r realmFields) {
	for _, p := range [...]uint32{r.funcProto, r.genFuncProto, r.asyncFuncProto, r.asyncGenFuncProto} {
		if p != 0 {
			vm.realmByFuncProto[p] = r.globalObj
		}
	}
}

// getFunctionRealm is GetFunctionRealm(fn) (spec 10.2.5), returning the global ref of fn's realm (or the
// current realm's global when it can't be determined). A wrapped function reports its target realm; a
// bound function its target's realm (step 2); a Proxy its [[ProxyTarget]]'s realm (step 3.b/c: "a proxy
// holds no realm of its own"); an ordinary function the realm whose %Function.prototype% is its
// [[Prototype]] (a function's [[Prototype]] is its realm's %Function.prototype% unless reassigned).
//
// Step 3.a is an ABRUPT completion, not a fallback: "If obj.[[ProxyHandler]] is null, throw a
// TypeError exception." A trap can revoke its own proxy mid-flight, which is how `new p()` throws when
// p's get trap revokes p (built-ins/Function/internals/Construct/base-ctor-revoked-proxy.js). Every
// spec call site marks it `?`, so this returns an error; use functionRealmOrCurrent for the two
// engine call sites that are not spec GetFunctionRealm invocations.
func (vm *VM) getFunctionRealm(fn value.Value) (uint32, error) {
	g, revoked := vm.functionRealmRef(fn)
	if revoked {
		return 0, vm.throwType("Cannot perform 'GetFunctionRealm' on a proxy that has been revoked")
	}
	return g, nil
}

// functionRealmOrCurrent answers "which realm does fn belong to" for the two engine paths that are NOT
// spec GetFunctionRealm call sites and must not acquire its step-3.a throw: OrdinaryCallBindThis
// (10.2.1.2 step 6.a.i) and the callee-realm swap of an ordinary built-in [[Call]] (10.3.1). A revoked
// proxy has no determinable realm there, which gets the current realm.
func (vm *VM) functionRealmOrCurrent(fn value.Value) uint32 {
	if g, revoked := vm.functionRealmRef(fn); !revoked && g != 0 {
		return g
	}
	return vm.globalObj
}

// functionRealmRef is the shared walk: it reports fn's realm global and whether the walk hit a
// REVOKED proxy (step 3.a), so only the spec call sites pay for building the error.
func (vm *VM) functionRealmRef(fn value.Value) (g uint32, revoked bool) {
	if !fn.IsFunction() {
		return vm.globalObj, false
	}
	cell := vm.objInternal(fn.Ref())
	if cell != 0 {
		switch vm.mem.Cell(mem.Ref(cell)).Tag {
		case value.TagWrappedFunc:
			// WrappedFunctionCreate sets obj.[[Realm]] to callerRealm — the realm the WRAPPER lives in
			// (WFHome), not the target's. GetFunctionRealm returns that [[Realm]] slot.
			return vm.readU32(cell, value.WFHomeOff), false
		case value.TagBound:
			return vm.functionRealmRef(value.NewFunction(vm.readU32(cell, value.BoundTargetOff)))
		case value.TagProxy:
			if vm.readU32(cell, value.ProxyHandlerOff) == 0 {
				return 0, true // step 3.a
			}
			if t := vm.readU32(cell, value.ProxyTargetOff); t != 0 {
				return vm.functionRealmRef(value.NewFunction(t))
			}
			return vm.globalObj, false
		}
		// Step 1: "If obj has a [[Realm]] internal slot, return obj.[[Realm]]." For a JS function that
		// is the realm its CODE was loaded in, which the engine stores as the owning module's scopeObj
		// (buildModule's global). The [[Prototype]] rule below is a stand-in that SetPrototypeOf can
		// break (CreateDynamicFunction step 18; built-ins/{Function,GeneratorFunction,
		// AsyncGeneratorFunction}/proto-from-ctor-realm-prototype.js). Only consulted when the
		// module's scope is a known realm global, so single-realm programs never reach it.
		if vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell && vm.readU32(cell, value.FuncKindOff) == value.FuncKindJS {
			if g := vm.modules[vm.fnRefMid(vm.readU32(cell, value.FuncTargetOff))].scopeObj; g != 0 {
				if g == vm.globalObj {
					return g, false
				}
				if _, known := vm.realmsByGlobal[g]; known {
					return g, false
				}
			}
		}
	}
	// Walk the [[Prototype]] CHAIN, not just the first link: an ordinary function's [[Prototype]] is
	// its realm's %Function.prototype%, but an intrinsic's need not be (%GeneratorFunction%.[[Prototype]]
	// is %Function%), see built-ins/{GeneratorFunction,AsyncGeneratorFunction}/
	// proto-from-ctor-realm-prototype.js. A function's chain reaches its own realm's
	// %Function.prototype% before any other realm's. Bounded, and skipped until a second realm exists.
	if vm.realmByFuncProto != nil {
		p := vm.readU32(fn.Ref(), value.ObjProtoOff)
		for hops := 0; p != 0 && hops < 64; hops++ {
			if g, ok := vm.realmByFuncProto[p]; ok {
				return g, false
			}
			p = vm.readU32(p, value.ObjProtoOff)
		}
	}
	return vm.globalObj, false
}

// protoFromNewTarget is GetPrototypeFromConstructor(newTarget, intrinsicDefaultProto) for a host
// constructor that builds its own exotic result (Array, ...): Get(newTarget, "prototype") when that is
// an Object (step 3), else the named intrinsic in newTarget's realm (step 4a). pick selects that
// intrinsic out of the target realm's snapshot rather than by global name, so a reassigned
// globalThis.Array cannot redirect it. Returns 0 for "keep the caller's default".
func (vm *VM) protoFromNewTarget(newTarget value.Value, pick func(realmFields) uint32) (uint32, error) {
	if !newTarget.IsObjectLike() {
		return 0, nil
	}
	proto, err := vm.getMemberValue(newTarget, vm.protoKeyRef())
	if err != nil {
		return 0, err
	}
	if proto.IsObjectLike() {
		return proto.Ref(), nil
	}
	return vm.realmIntrinsicProto(newTarget, pick)
}

// realmIntrinsicProto is GetPrototypeFromConstructor's step 3.a on its own: the intrinsic a construction
// falls back to when Get(constructor,"prototype") is not an Object comes from GetFunctionRealm's realm,
// not the running one. pick reads it out of the realm's snapshot, not by global name.
//
// Returns 0 for "keep the caller's default" (every case until a second realm exists). The
// GetFunctionRealm call is not skipped in the single-realm case: its step 3.a TypeError for a revoked
// proxy is reachable without a second realm.
func (vm *VM) realmIntrinsicProto(ctor value.Value, pick func(realmFields) uint32) (uint32, error) {
	g, err := vm.getFunctionRealm(ctor)
	if err != nil {
		return 0, err
	}
	if g == 0 || g == vm.globalObj {
		return 0, nil
	}
	if rf, ok := vm.realmsByGlobal[g]; ok {
		return pick(*rf), nil
	}
	return 0, nil
}

// calleeRealmSwitch temporarily switches the active realm to fn's own [[Realm]] for the duration of a
// built-in [[Call]], per spec 10.3.1: "Set the Realm of calleeContext to F.[[Realm]]." Mirrors
// callWrapped's save/loadRealm pattern (shadowrealm.go). Free (one nil check) when no realm has been
// created, and a no-op when fn's realm is already active. Returns the saved fields to restore (via
// loadRealm) and whether a switch happened.
//
// The saved fields come back by pointer, nil unless a switch happened: realmFields is several hundred
// bytes, and returning it by value made every host call zero and copy the whole struct.
func (vm *VM) calleeRealmSwitch(fn value.Value) (saved *realmFields, swapped bool) {
	if vm.realmsByGlobal == nil || vm.sameRealmHost(fn) {
		return nil, false
	}
	g := vm.functionRealmOrCurrent(fn)
	if g == 0 || g == vm.globalObj {
		return nil, false
	}
	rf, ok := vm.realmsByGlobal[g]
	if !ok {
		return nil, false
	}
	if n := len(vm.realmFree); n > 0 {
		saved, vm.realmFree = vm.realmFree[n-1], vm.realmFree[:n-1]
	} else {
		saved = new(realmFields)
	}
	vm.heldRealms = append(vm.heldRealms, vm.realmID)
	*saved = vm.saveRealm()
	vm.loadRealm(rf)
	return saved, true
}

// restoreCallerRealm makes the realm calleeRealmSwitch saved the running one again and keeps its
// snapshot for the next switch. It stays a call for realmSaveRestore's reason: callHost, which is on
// the Go stack for as long as its builtin runs, would carry the snapshot's copy in its frame.
//
//go:noinline
func (vm *VM) restoreCallerRealm(saved *realmFields) {
	vm.releaseRealm(saved.realmID)
	vm.loadRealm(saved)
	vm.realmFree = append(vm.realmFree, saved)
}

// crossRealmCallee reports whether calling fn would switch realms — the test a call path uses when it
// cannot host the switch itself and must hand the call to one that can. Free (one nil check) until a
// second realm exists.
func (vm *VM) crossRealmCallee(fn value.Value) bool {
	if vm.realmsByGlobal == nil || vm.sameRealmHost(fn) {
		return false
	}
	g := vm.functionRealmOrCurrent(fn)
	if g == 0 || g == vm.globalObj {
		return false
	}
	_, ok := vm.realmsByGlobal[g]
	return ok
}

// realmSave is one entry of the callee-realm stack: the frame an ordinary [[Call]] pushed, paired with
// the realm to make active again when that frame is popped.
//
// Why a Go-side stack and not a call-record field or an arena-resident realm pointer: a realm is
// already reachable by one word (its global-object ref, mapped by vm.realmsByGlobal), and an
// arena-resident realm record would add an indirection to the hot realm-field reads, a permanent tax
// on every execution to serve cross-realm conformance. What has to ride a call is a one-word
// "restore this on return" marker, which this stack is. realmFields also holds Go maps and
// value.Values, so it could not live in the arena as-is.
type realmSave struct {
	frame mem.Ref
	saved realmFields
}

// pushCalleeRealm is PrepareForOrdinaryCall (10.2.1) steps 4-6 for the IN-LOOP call paths: it makes the
// callee's own [[Realm]] the running context's Realm and remembers the caller's, keyed by the callee
// frame that OpCall just pushed. Free when no second realm has ever been created (calleeRealmSwitch's
// nil-map test) and a no-op when the callee's realm is already active, so an ordinary same-realm call
// pays exactly one branch.
// Restoration is keyed by FRAME REF and popped where a frame is popped (OpReturn and catchThrow's
// unwind walk), not by comparing frame addresses: a generator's frame is heap allocated while an
// ordinary callee's is on the stack, so any address ordering would mis-unwind out of a generator body.
func (vm *VM) pushCalleeRealm(frame mem.Ref, fn value.Value) {
	saved, swapped := vm.calleeRealmSwitch(fn)
	if swapped {
		vm.realmSaves = append(vm.realmSaves, realmSave{frame, *saved})
		vm.realmFree = append(vm.realmFree, saved)
		vm.releaseRealm(saved.realmID)
	}
}

// pushResumeRealm makes the realm a suspended function's code was loaded in the running one for a
// resumption of its frame (stepFrame), reporting whether it switched. Free until a second realm exists.
func (vm *VM) pushResumeRealm(frame mem.Ref, target uint32) bool {
	if vm.realmsByGlobal == nil {
		return false
	}
	g := vm.modules[vm.fnRefMid(target)].scopeObj
	if g == 0 || g == vm.globalObj {
		return false
	}
	rf, ok := vm.realmsByGlobal[g]
	if !ok {
		return false
	}
	vm.realmSaves = append(vm.realmSaves, realmSave{frame, vm.saveRealm()})
	vm.loadRealm(rf)
	return true
}

// popCalleeRealm restores the caller's realm when the frame that switched is popped (OrdinaryCallEvaluateBody
// completing, or an unwind discarding the frame). A frame that did not switch has no entry, so this is a
// single length test on the overwhelmingly common return.
func (vm *VM) popCalleeRealm(frame mem.Ref) {
	if n := len(vm.realmSaves); n != 0 && vm.realmSaves[n-1].frame == frame {
		vm.loadRealm(&vm.realmSaves[n-1].saved)
		vm.realmSaves = vm.realmSaves[:n-1]
	}
}

// realmSaveMark / realmSaveRelease bracket a dispatch that returns to Go (vm.Call, construct, a
// generator step). An uncaught throw unwinds straight past every OpReturn, so cross-realm activations
// the dispatch entered are discarded without popCalleeRealm ever running; the Go boundary that owns the
// dispatch unwinds them at its own watermark.
//
// Release must RESTORE, not merely truncate. realmSaves[mark] is the realm that was running when the
// boundary was entered, so dropping the entries without loading it leaves the first cross-realm
// callee's realm active forever (e.g. `assert.throws(T, function(){ c1.access(c2) })`: the boundary
// does not itself switch, calls cross-realm, and throws).
func (vm *VM) realmSaveMark() int { return len(vm.realmSaves) }

func (vm *VM) realmSaveRelease(mark int) {
	if len(vm.realmSaves) > mark {
		vm.realmSaveRestore(mark)
	}
}

// realmSaveRestore is realmSaveRelease's restore. It stays a call: inlined, the realm snapshot it
// passes by value (~2.6 KB) sits in the frame of every caller, a host call's step among them, for as
// long as that caller is on the Go stack.
//
//go:noinline
func (vm *VM) realmSaveRestore(mark int) {
	vm.loadRealm(&vm.realmSaves[mark].saved)
	vm.realmSaves = vm.realmSaves[:mark]
}

// markRealm marks every heap ref a realm snapshot holds. An INACTIVE realm — one parked on the
// callee-realm stack while its caller runs, or registered in realmsByGlobal — is reachable only from
// Go, so without this the collector would sweep the intrinsics a cross-realm return is about to restore.
// markRoots runs it over the ACTIVE realm too (a snapshot of the live fields), so the two cannot drift.
func (vm *VM) markRealm(r *realmFields) {
	vm.tracer.MarkShape(r.objectRoot)
	for _, ref := range [...]uint32{
		r.globalObj, r.globalLexicalObj, r.evalFnRef,
		r.objectProto, r.arrayProto, r.funcProto, r.numberProto, r.stringProto, r.boolProto,
		r.arrayIntrinsicCtor, r.generatorProto, r.arrayIterProto, r.stringIterProto, r.iteratorProto,
		r.iterHelperProto, r.symbolProto, r.bigintProto, r.mapProto, r.setProto, r.mapIterProto,
		r.setIterProto, r.arrayBufferProto, r.sharedArrayBufferProto, r.dataViewProto, r.dateProto,
		r.regexpProto, r.regexpIntrinsicCtor, r.regexpStringIterProto, r.localeProto, r.numberFormatProto, r.dateTimeFormatProto,
		r.listFormatProto, r.pluralRulesProto, r.collatorProto, r.relativeTimeFormatProto,
		r.displayNamesProto, r.durationFormatProto, r.typedArrayCtor, r.typedArrayProto,
		r.promiseProto, r.asyncFromSyncProto, r.disposableStackProto, r.asyncDisposableStackProto,
		r.asyncGenProto, r.asyncIteratorProto, r.genFuncProto, r.asyncFuncProto, r.asyncGenFuncProto,
		r.abstractModuleSourceProto,
		// %SegmentsPrototype% / %SegmentIteratorPrototype% are reachable by no property path, so for a
		// realm that is not running this snapshot is the ONLY thing that reaches them.
		r.segmenterProto, r.segmentsProto, r.segmentIterProto,
		r.iteratorCtor, r.objectCtor, r.wrapForValidIterProto,
		r.arrayIterNextFn, r.stringCtorRef, r.numberCtorRef,
		r.arrayMapRef, r.arrayReduceRef, r.arrayCtorFold, r.arraySpeciesGetter,
	} {
		vm.markObjRef(ref)
	}
	for _, ref := range r.taProtos {
		vm.markObjRef(ref)
	}
	for _, ref := range r.taCtors {
		vm.markObjRef(ref)
	}
	for _, ref := range r.temporalProtos {
		vm.markObjRef(ref)
	}
	for _, ref := range r.temporalCtors {
		vm.markObjRef(ref)
	}
	for _, ref := range r.arrayMethodFns {
		vm.markObjRef(ref)
	}
	for _, ref := range r.generatorMethods {
		vm.markObjRef(ref)
	}
	// The identity tables are ROOTS, not caches: a fold proves `callee === table[i]` by comparing refs,
	// so a swept entry would match whatever function later reused its cell.
	r.tableObjRefs(func(_ string, _ int, ref uint32) { vm.markObjRef(ref) })
	// legacyCallerAcc / legacyArgumentsAcc are pinned TagAccessor cells, never swept and not objects
	// (marking one as an object would walk its body as an entry table); their getters are rooted here.
	for _, ref := range r.errProtos {
		vm.markObjRef(ref)
	}
	for _, src := range r.moduleSources {
		vm.markReachable(src)
	}
	// %Intl%.[[FallbackSymbol]] is a SYMBOL cell, not an object: marking it through markObjRef would
	// walk its body as an entry table (an out-of-range Mark, a hard panic under GC stress).
	vm.markSymbolRef(r.intlFallbackSym)
	for _, v := range [...]value.Value{
		r.dataViewCtor, r.localeCtor, r.numberFormatCtor, r.dateTimeFormatCtor, r.listFormatCtor,
		r.pluralRulesCtor, r.collatorCtor, r.relativeTimeFormatCtor, r.displayNamesCtor,
		r.durationFormatCtor, r.segmenterCtor, r.promiseCtor, r.promiseResolveFn, r.promiseRejectFn, r.promiseAggFn, r.finallyDrain,
		r.promiseAnyFn, r.throwTypeErrorFn, r.capabilityExecutorFn,
		r.asyncFromSyncUnwrapFn, r.asyncFromSyncCloseRejectFn, r.asyncDisposeContinueFn,
		r.abstractModuleSourceCtor,
		r.arrayValuesFn, r.fromAsyncFulfillFn, r.fromAsyncRejectFn, r.asyncIterDisposeUnwrapFn,
		r.legacyCallerGet, r.legacyArgumentsGet,
	} {
		vm.markReachable(v)
	}
	if r.reLast != nil {
		vm.markReachable(r.reLast.val)
	}
	vm.markNativeMatch(r)
	for _, v := range r.boundHosts {
		vm.markReachable(v)
	}
	vm.markReachable(r.consoleTarget)
	vm.markReachable(r.consoleRun)
}

// foldRefList is the fold table's slot list (slot i's kind says what foldMethodRefs[i] holds).
var foldRefList = bytecode.FoldRefList()

// tableObjRefs calls f with every OBJECT ref (a function or a holder) the realm's identity tables
// hold, with the table's name and slot for a test's report. The tables also hold interned keys and
// symbols (pinned or rooted as well-known symbols, and not objects) and property-entry ADDRESSES
// (cellRef+entryOff, interior to a holder listed here); neither may be marked as an object.
func (r *realmFields) tableObjRefs(f func(table string, slot int, ref uint32)) {
	each := func(table string, refs []uint32) {
		for i, ref := range refs {
			if ref != 0 {
				f(table, i, ref)
			}
		}
	}
	each("mathMethodRefs", r.mathMethodRefs[:])
	each("predMethodRefs", r.predMethodRefs[:])
	each("pushMethodRefs", r.pushMethodRefs[:]) // every slot is a function or a prototype
	t := &r.forOfMethodRefs
	for _, id := range [...]int{
		value.ForOfNextFnID, value.ForOfArrayProtoID, value.ForOfArrayIterProtoID, value.ForOfIteratorProtoID,
		value.ForOfObjectProtoID, value.ForOfValuesFnID, value.ForOfMapProtoID, value.ForOfMapIterProtoID,
		value.ForOfMapIterUpID, value.ForOfMapObjectProtoID, value.ForOfSetProtoID, value.ForOfSetIterProtoID,
	} {
		if t[id] != 0 {
			f("forOfMethodRefs", id, t[id])
		}
	}
	for id := 0; id < int(bytecode.NumArrayMethods); id++ {
		if s := value.ArrayMethodSlot(id, value.ArrayMethodFn); t[s] != 0 {
			f("forOfMethodRefs", s, t[s])
		}
	}
	for i, ref := range r.foldMethodRefs {
		if ref == 0 {
			continue
		}
		switch foldRefList[i].Kind {
		case bytecode.FoldRefMethod, bytecode.FoldRefObject, bytecode.FoldRefGetter:
			f("foldMethodRefs", i, ref)
		}
	}
	for i, ref := range r.methodGuardRefs {
		if ref == 0 {
			continue
		}
		switch i % bytecode.MGSlotsPerRow {
		case bytecode.MGSlotHolder, bytecode.MGSlotFn:
			f("methodGuardRefs", i, ref)
		}
	}
	for i := 2; i < len(r.reGuardRefs); i += reGuardSlotsPer { // the function slot of each probe
		if ref := r.reGuardRefs[i]; ref != 0 {
			f("reGuardRefs", i, ref)
		}
	}
}

// EvalInRealmHostDefined is EvalScriptHostDefined with the realm owning globalRef current (V8's
// Context::Enter around a script's Run), restoring the caller's realm after. ok is false when
// globalRef names no realm.
func (vm *VM) EvalInRealmHostDefined(globalRef uint32, name, src string, hostDefined value.Value) (res value.Value, ok bool, err error) {
	r, found := vm.realmsByGlobal[globalRef]
	if !found {
		return value.Undefined, false, nil
	}
	saved := vm.holdRealm()
	vm.loadRealm(r)
	res, err = vm.EvalScriptHostDefined(name, src, hostDefined)
	vm.restoreRealm(&saved)
	return res, true, err
}

// SetCodeGenerationFromStrings is V8's Context::AllowCodeGenerationFromStrings for the realm whose
// global is globalRef: while disallowed, eval of a string and the Function constructors throw.
func (vm *VM) SetCodeGenerationFromStrings(globalRef uint32, allow bool) {
	if allow {
		delete(vm.codeGenDisallowed, globalRef)
		return
	}
	if vm.codeGenDisallowed == nil {
		vm.codeGenDisallowed = map[uint32]bool{}
	}
	vm.codeGenDisallowed[globalRef] = true
}

// ensureCanCompileStrings is HostEnsureCanCompileStrings: the current realm may compile a string.
func (vm *VM) ensureCanCompileStrings() error {
	if vm.codeGenDisallowed[vm.globalObj] {
		return vm.codeGenError()
	}
	return nil
}

func (vm *VM) codeGenError() error {
	return &ThrownError{Value: mustError(vm, "EvalError", "Code generation from strings disallowed for this context")}
}

// CodeGenVerdict is what a ModifyCodeGenHook decides: whether code generation is allowed and, when
// Has, the source to compile in place of the one asked about.
type CodeGenVerdict struct {
	Allowed bool
	Has     bool
	Source  string
}

// ModifyCodeGenHook is V8's ModifyCodeGenerationFromStringsCallback2, asked about source, the
// argument of an eval or the source a Function constructor built, whenever the current realm
// disallows code generation from strings or source is no string. codeLike is whether source is a
// code-like object (for a Function constructor: whether all its arguments are).
type ModifyCodeGenHook func(source value.Value, codeLike bool) (CodeGenVerdict, error)

// SetModifyCodeGenHook installs fn (nil: none), as V8's
// Isolate::SetModifyCodeGenerationFromStringsCallback does.
func (vm *VM) SetModifyCodeGenHook(fn ModifyCodeGenHook) { vm.modifyCodeGen = fn }

// codeLike reports whether v is a code-like object (ObjCodeLikeAux), V8's Object::IsCodeLike.
func (vm *VM) codeLike(v value.Value) bool {
	return v.IsObjectLike() && vm.mem.Cell(mem.Ref(v.Ref())).Aux&value.ObjCodeLikeAux != 0
}

// IsCodeLike reports whether v is a code-like object.
func (vm *VM) IsCodeLike(v value.Value) bool { return vm.codeLike(v) }

// validateDynamicSource is V8's Compiler::ValidateDynamicCompilationSource: the code to compile for
// src and true, or false when there is none, which leaves an eval's argument unchanged. A string
// compiles as it is while the current realm allows code generation; otherwise the code generation
// hook decides, the source it gives or else src compiling when it allows, and with no hook, only a
// non-string escapes the EvalError.
func (vm *VM) validateDynamicSource(src value.Value, codeLike bool) (string, bool, error) {
	allowed := !vm.codeGenDisallowed[vm.globalObj]
	if allowed && src.IsString() {
		return vm.strContentBE(src.Ref()), true, nil
	}
	if vm.modifyCodeGen != nil {
		e := vm.enterGoCallback()
		v, err := vm.modifyCodeGen(src, codeLike)
		vm.leaveGoCallback(&e)
		if err != nil {
			return "", false, err
		}
		switch {
		case !v.Allowed:
			return "", false, vm.codeGenError()
		case v.Has:
			return v.Source, true, nil
		case src.IsString():
			return vm.strContentBE(src.Ref()), true, nil
		}
		return "", false, nil
	}
	if src.IsString() {
		return "", false, vm.codeGenError()
	}
	return "", false, nil
}

// evalSourceOf is validateDynamicSource for the argument of an eval.
func (vm *VM) evalSourceOf(src value.Value) (string, bool, error) {
	if src.IsString() && !vm.codeGenDisallowed[vm.globalObj] {
		return vm.strContentBE(src.Ref()), true, nil
	}
	return vm.validateDynamicSource(src, !src.IsString() && vm.codeLike(src))
}

// InRealm runs f with the realm owning globalRef current, as V8's Context::Scope enters a context:
// what f makes and runs belongs to that realm. ok is false when globalRef is no context's global.
func (vm *VM) InRealm(globalRef uint32, f func() error) (ok bool, err error) {
	r, found := vm.realmsByGlobal[globalRef]
	if !found {
		return false, nil
	}
	saved := vm.holdRealm()
	vm.loadRealm(r)
	defer vm.restoreRealm(&saved)
	return true, f()
}

// EvalInRealm runs src as global Script code with the realm whose global is globalRef current (the
// current one when 0), then restores the caller's realm. A ref alone does not keep a realm: one whose
// global and functions nothing reaches is collected, and its ref names no realm.
func (vm *VM) EvalInRealm(globalRef uint32, src string) (value.Value, error) {
	res, ok, err := vm.inRealm(globalRef, func() (value.Value, error) { return vm.EvalScript(src) })
	if !ok {
		return value.Undefined, fmt.Errorf("js: EvalInRealm: %d is no realm's global", globalRef)
	}
	return res, err
}
