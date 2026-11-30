package runtime

// Garbage collection: a non-moving mark-sweep cycle driven from the VM's safe points (the top of the
// dispatch loop). markReachable (object.go) walks the object graph; this file enumerates the ROOTS.
//
// Why safe-point-only: mid-instruction, a handler/host-builtin often holds a freshly-allocated cell
// in a Go local not yet reachable from any root; collecting there would sweep it. Non-moving means
// refs never change.

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// collect runs one full mark-sweep. Call ONLY at a safe point (see file comment).
func (vm *VM) collect() {
	if vm.gcHold > 0 {
		return // a host holds raw values (HoldCollection); the pressure that asked persists
	}
	// No allocations since the last sweep and no pressure: skip the whole-live-set mark. Pressure
	// (which gcStress forces) never skips.
	if vm.mem.AllocsSinceSweep() == 0 && !vm.mem.HeapPressure() {
		return
	}
	vm.flushHost()
	if layoutCheckOn {
		vm.checkLayouts()
	}
	vm.ctorProtoCache = nil // a collection may free a constructor and let its ref be reused
	vm.dropShapeRootCache()
	// Lowered activations on the stack: collect only when every parked one is attributable to a
	// mapped exit site (the precise walk); otherwise defer this cycle. Decided before any marking.
	vm.gcLowered = nil
	if vm.loweredDepth > 0 {
		ls, ok := vm.nat.ScanParked()
		if !ok {
			return
		}
		vm.gcLowered = &ls
	}
	// The off-arena SharedArrayBuffer census (sabstore.go) is taken DURING the mark, by
	// markInternalCell's TagArrayBuffer arm, so it must start empty here — it describes this cycle's
	// live set and nothing older.
	if vm.gcPrologue != nil {
		vm.gcPrologue()
	}
	if vm.gcObserver != nil {
		vm.gcObserver(true)
	}
	vm.sabCensusBegin()
	vm.mem.BeginCollection()
	vm.markRoots()
	// Weak references see the finished mark: a FinalizationRegistry record whose target went unmarked
	// is collected here (and its cleanup job queued) before the sweep frees the target.
	vm.finRegWeakPass()
	vm.tracer.ClearDeadWeak()
	// A parked lowered activation owns cells above heapNext that only its inline bump path knows
	// about; reclaiming the bump region under it would hand that memory out twice (mem.SetNoShrink).
	vm.pruneMapIters()
	vm.mem.SetNoShrink(vm.gcLowered != nil)
	vm.reclaimHostFuncs()
	vm.mem.Sweep()
	vm.mem.SetNoShrink(false)
	vm.dropIdxMemo() // the memo's prototype ref may now name another cell
	// After the sweep, "in the census" means "still has a live cell": release every adopted off-arena
	// store that no longer does. The early-bail paths above need no equivalent — no mark means no
	// sweep means nothing died.
	vm.sabReconcile()
	vm.extReconcile()
	vm.publishSweepGen() // refresh the ext-slot IC sweepGen guard
	vm.gcLowered = nil
	if vm.gcObserver != nil {
		vm.gcObserver(false)
	}
}

// markRoots marks every root: VM intrinsics/symbols/globals, the module table, the microtask queue, the
// running generator frame, and every live stack-frame register. markReachable then closes over the
// transitive object graph, so this list IS the complete live-set seed.
func (vm *VM) markRoots() {
	vm.tracer.Weak = vm.tracer.Weak[:0]
	vm.markRootSet()
	vm.markRemembered()
	vm.tracer.MarkEphemerons()
}

// markRootSet marks the roots themselves; markRoots adds the tenured cells the barrier caught.
func (vm *VM) markRootSet() {
	// The running realm's intrinsics: the list markRealm marks for a parked one, applied to a snapshot of
	// the live fields (TestEveryRealmFieldIsRooted checks a field added to realmFields is rooted).
	active := vm.saveRealm()
	vm.markRealm(&active)
	vm.markObjRef(vm.symbolRegistry)                  // holds registered Symbol.for symbols; shared by every realm
	for _, d := range vm.finRegDue[vm.finRegDueAt:] { // queued cleanups
		vm.markReachable(d.cb)
		vm.markReachable(d.held)
		vm.markReachable(d.token)
	}
	for _, v := range vm.keptObjects { // WeakRef targets kept alive until their job ends
		vm.markReachable(v)
	}
	// The well-known symbols, shared by every realm.
	for _, s := range [...]uint32{
		vm.symIterator, vm.symAsyncIterator, vm.symToPrimitive, vm.symToStringTag, vm.symDispose,
		vm.symAsyncDispose, vm.symConcatSpread, vm.symUnscopables, vm.symSpecies, vm.symMatch,
		vm.symMatchAll, vm.symReplace, vm.symSearch, vm.symSplit,
	} {
		vm.markSymbolRef(s)
	}
	// Every realm that is not the active one: the caller realms parked on the callee-realm stack by an
	// in-flight cross-realm call (10.2.1), and every realm CreateRealm registered. Both are reachable
	// only from Go, so nothing else would keep a non-running realm's intrinsics alive — and a swept
	// %TypeError% is exactly what a cross-realm return would restore into.
	for i := range vm.realmSaves {
		vm.markRealm(&vm.realmSaves[i].saved)
	}
	for _, r := range vm.realmsByGlobal {
		vm.markRealm(r)
	}
	// Module table: scope objects (their property boxes cover declared globals) + namespace caches.
	// Const pools are pinned, their const strings/bigints individually pinned, so they need no marking;
	// the scope-object slot and global boxes are reached via the scope object above.
	for _, m := range vm.modules {
		vm.markObjRef(m.scopeObj)
		vm.markReachable(m.namespace)
		vm.markReachable(m.deferredNs) // [[DeferredNamespace]]: cached per module, so it outlives every binding
		vm.markReachable(m.evalPromise)
		vm.markReachable(m.evalError) // [[EvaluationError]]: re-thrown by every later import
		vm.markReachable(m.hostDefined)
		vm.markObjRef(m.metaObj) // the lazily-created import.meta object
		vm.markEnv(m.envRef)     // the Module Environment Record (0 until the module is linked)
	}
	// [[ModuleSource]] objects: cached per module RECORD (by resolved path), not per module table entry —
	// a source-phase request never registers its target module, so these are reachable from nowhere else.
	for _, src := range vm.moduleSources {
		vm.markReachable(src)
	}
	// Realm tagged-template cache: each frozen template object outlives any single evaluation.
	for _, ref := range vm.templateCache {
		vm.markObjRef(ref)
	}
	for _, v := range vm.hostRoots {
		vm.markReachable(v)
	}
	for _, v := range vm.hostLocals {
		vm.markReachable(v)
	}
	for _, v := range vm.privateSyms {
		vm.markReachable(v)
	}
	vm.markReachable(vm.ContinuationData())
	vm.markReachable(vm.prepareStackTrace)
	vm.markObjRef(vm.callSiteProto)
	vm.markObjRef(vm.capturedStackGet)
	vm.markObjRef(vm.capturedStackSet)
	for _, fn := range vm.promiseHooks {
		vm.markReachable(fn)
	}
	// Microtask queue (TagReaction FIFO).
	for r := vm.jobHead(); r != 0; r = vm.readU32(r, value.ReactNextOff) {
		vm.markReaction(r)
	}
	// In-flight promise machinery: the reaction runReaction popped off the queue and is currently
	// executing, and an async function's result promise during its synchronous first segment. Both are
	// reachable from nowhere in the arena while the JS they drive runs (see the liveReacts /
	// livePromCells field comments in vm.go for the silent-tail-loss this prevents).
	for _, r := range vm.liveReacts {
		vm.markReaction(r)
	}
	for _, c := range vm.livePromCells {
		vm.markReachable(vm.promiseObj(c))
	}
	for _, s := range vm.jsonActive {
		s.markRoots()
	}
	// Outstanding Atomics.waitAsync promises (waiter.go). Nothing in the arena points at these: the
	// result object userland got back may be long dead, and the waiter record that will settle them
	// lives in process-global Go state. Unrooted, one collect would sweep a promise another agent is
	// still going to resolve.
	for _, w := range vm.asyncWaits {
		vm.markReachable(vm.promiseObj(w.promCell))
	}
	// Rejection-tracker records the host has not taken yet (TrackRejections).
	for _, rr := range vm.rejectionLog {
		vm.markReachable(vm.promiseObj(rr.promCell))
	}
	// Generator/async frames currently being DRIVEN (heap TagFrames, not on the stack) — EVERY level
	// of the nest, not just the innermost: curGen is only the top of this stack, and the outer levels
	// live in Go locals. See the genRoots field comment. Suspended generators nobody is driving are
	// reached through the object graph.
	for _, g := range vm.genRoots {
		vm.mem.Mark(mem.Ref(g))
		vm.markGeneratorFrame(g)
	}
	for _, v := range vm.closeRoots {
		vm.markReachable(v)
	}
	// Exit-protocol roots: the rtVal-store staging slot (live between two ADJACENT service
	// exits) and the pinned for-of scratch result, whose value entry references live cells
	// (pinning exempts the cell from sweep but does not mark its referents).
	vm.markReachable(vm.stagedVal)
	if vm.iterScratch != 0 {
		vm.markObjRef(vm.iterScratch)
	}
	// The for-in enum cache's key arrays: the cell is untraced, and a cached array may be referenced
	// by nothing else between two loops (see fillEnumCache).
	vm.markEnumCache()
	// Every live stack frame's registers (+ this / funcObj / newTarget). The packed call-record slot
	// never decodes to a ref kind (its word0 = caller|retFunc<<32 is ≥2^32 or an 8-aligned frame
	// offset/0), so markReachable harmlessly ignores it. A frame parked at a native exit is walked
	// by markLoweredFrame; an exit's carried operands ride the registry, not frames.
	var lowered map[uint32]shared.ParkedFrame
	if vm.gcLowered != nil {
		lowered = vm.gcLowered.Frames
		vm.markCarried(vm.gcLowered.Carried)
	}
	vm.mem.WalkFrames(func(frame mem.Ref, n uint32) {
		// A native frame running bytecode is walked over its bytecode window (deoptFrame).
		if s, ok := vm.deoptSlots(frame); ok {
			if s < n {
				n = s
			}
		} else if m, ok := lowered[uint32(frame)]; ok {
			vm.markLoweredFrame(frame, m)
			return
		}
		base := frame + mem.FrameHeaderSize
		for i := uint32(0); i < n; i++ {
			vm.markReachable(value.FromPair(vm.mem.ReadSlot(base + mem.Ref(i)*mem.SlotSize)))
		}
	})
}

// markRemembered re-traces every TENURED cell the write barrier caught mutating since tenure, so
// the young cells it now points at become reachable. Children are pushed by tag, mirroring markOne.
// The set only ever grows.
func (vm *VM) markRemembered() {
	for _, ref := range vm.mem.Remembered() {
		switch vm.mem.Cell(mem.Ref(ref)).Tag {
		case value.TagObject:
			vm.markObjectBody(uint32(ref))
		case value.TagPropExt:
			vm.markExtBlockChain(uint32(ref))
		case value.TagValueBox:
			vm.markPush(vm.readBox(uint32(ref)))
		case value.TagEnv:
			vm.markEnvBody(uint32(ref))
		case value.TagConsString: // a tenured rope flattened since: its left is the young flat cell
			vm.markStringCell(vm.readU32(uint32(ref), value.ConsLeftOff))
			vm.markStringCell(vm.readU32(uint32(ref), value.ConsRightOff))
		default:
			// Elements / array-dict / hash tables / promise / …: markOne's internal-cell dispatch —
			// unknown or ref-free tags are leaves there, same as when reached through an object.
			vm.markInternalCell(uint32(ref))
		}
	}
	vm.markReachable(value.Undefined) // drain everything the arms pushed (Undefined itself is a no-op)
}

// markExtBlockChain walks a property-extension block STANDALONE: every slot with a non-zero
// name that is not tombstoned is traced like a live entry. Sound because an unused slot's name and
// flags words are always zero (blocks are alloc-zeroed; delete/compaction zero a vacated slot).
// The walk continues into YOUNG successor blocks and stops at a tenured one, which sits in the
// remembered set on its own if mutated.
func (vm *VM) markExtBlockChain(ref uint32) {
	for ref != 0 {
		n := int(vm.mem.Cell(mem.Ref(ref)).Size-mem.CellHeaderSize-value.ExtEntriesOff) / value.PropEntrySize
		for j := 0; j < n; j++ {
			eOff := value.ExtEntriesOff + j*value.PropEntrySize
			nameRef := vm.readU32(ref, eOff+value.PropNameOff)
			if nameRef == 0 || vm.readU32(ref, eOff+value.PropFlagsOff)&value.PropDeleted != 0 {
				continue
			}
			vm.markEntrySlot(ref, eOff, nameRef)
		}
		next := vm.readU32(ref, value.ExtNextOff)
		if next == 0 || vm.mem.IsTenured(mem.Ref(next)) {
			return
		}
		vm.mem.Mark(mem.Ref(next))
		ref = next
	}
}

// tenureBuiltins seals everything live right after builtin installation as the immortal heap
// prefix, so a collect stops re-marking the static builtin graph. Only sound BEFORE any user code
// runs: the lowered tiers' inline stores are exempt from the write barrier because nothing they can
// store into predates tenure. A second realm installs builtins mid-run (not a safe point), so
// tenure runs only once, from an empty stack.
func (vm *VM) tenureBuiltins() {
	if vm.mem.Tenured() || vm.hostCallDepth != 0 || vm.mem.StackUsed() != 0 {
		return
	}
	vm.markRoots()
	vm.finRegWeakPass()
	vm.tracer.ClearDeadWeak()
	vm.pruneMapIters()
	vm.mem.SetNoShrink(vm.gcLowered != nil)
	vm.reclaimHostFuncs()
	vm.mem.Sweep()
	vm.mem.SetNoShrink(false)
	vm.dropIdxMemo()     // the memo's prototype ref may now name another cell
	vm.publishSweepGen() // refresh the ext-slot IC sweepGen guard
	vm.mem.Tenure()
	vm.publishSweepGen() // and the young/tenured boundary Tenure just moved (mirror word 2)
}

// traceHook traces the internal cells whose tracing needs the VM's state (heap.Tracer.Hook).
func (vm *VM) traceHook(tag uint8, ref uint32) {
	switch tag {
	case value.TagGenerator:
		vm.markGeneratorFrame(ref)
	case value.TagArrayBuffer:
		vm.sabCensusAdd(ref)
		vm.extCensusAdd(ref)
	}
}
