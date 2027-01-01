package runtime

// Garbage collection: a non-moving mark-sweep cycle driven from the VM's safe points (the top of the
// dispatch loop). markReachable (object.go) walks the object graph; this file enumerates the ROOTS.
//
// Why safe-point-only: mid-instruction, a handler/host-builtin often holds a freshly-allocated cell
// in a Go local not yet reachable from any root; collecting there would sweep it. Non-moving means
// refs never change.

import (
	"fmt"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	shared "github.com/samyfodil/warp/internal/vm"
)

// stressFullEvery is how many collections pass from one full collection to the next in generational
// mode under the stress option (mem.SetGCStress).
const stressFullEvery = 16

// WithGenerational keeps generations in the arena (docs/82): most collections are minor ones, which
// mark from the roots and the cells stored into since the last collection and sweep only what was
// allocated since. The memory must be fresh.
func WithGenerational() Option {
	return func(vm *VM) { vm.mem.SetGenerational(true) }
}

// genForTest and genVerifyForTest are the generations setting of the VMs made from now on (tests):
// WithGenerational, and with verify minor collections checked (verifyDue, verifyMinor) and the sweep
// poisoning what it frees.
var genForTest, genVerifyForTest bool

// SetGenerationalForTest sets genForTest and genVerifyForTest and returns the restore func.
func SetGenerationalForTest(on, verify bool) (restore func()) {
	oldOn, oldVerify := genForTest, genVerifyForTest
	genForTest, genVerifyForTest = on, verify
	return func() { genForTest, genVerifyForTest = oldOn, oldVerify }
}

// minorDue reports whether the next collection is a minor one: in generational mode, until the
// memory says a full one is due, or all but every stressFullEvery-th under the stress option, and
// never while reducing memory, asked for a full one (gcFull, or the gc extension's) or for the
// memory the buffers hold outside the arena (mem.ExternalDue); always when the gc extension asked
// for a minor one.
func (vm *VM) minorDue() bool {
	switch {
	case !vm.mem.Generational() || vm.mem.ReducingMemory() || vm.gcFull || vm.gcForced == gcForcedMajor ||
		vm.mem.ExternalDue():
		return false
	case vm.gcForced == gcForcedMinor:
		return true
	case vm.mem.GCStress():
		return vm.gcCycles%stressFullEvery != stressFullEvery-1
	}
	return !vm.mem.FullDue()
}

// collect runs one mark-sweep, a minor one when minorDue. Call ONLY at a safe point (see file
// comment).
func (vm *VM) collect() {
	if vm.gcHold > 0 {
		vm.mem.DeferPacing()
		return // a host holds raw values (HoldCollection); the pressure that asked persists
	}
	if vm.profiling {
		defer vm.profGCEnd(vm.profGCStart())
	}
	// An incremental mark (docs/83, incremental.go): the pressure asks for its start or its next step
	// until its work is done or the collection's own trigger comes; then this collection is its final
	// pause. A collection asked for in full, reducing memory or for the memory the buffers hold outside
	// the arena (rare: one per 64 MB it grows) drops it and marks afresh: it frees what died since the
	// mark began. In generational mode a mark begins only where a full collection would run. A lazy
	// sweep under way (mem.SweepStep) is stepped the same way, and a collection finishes it as it
	// begins. A collection the gc extension asked for (gcForced) steps nothing: it collects, a minor
	// one asked for while a mark is under way that mark's final pause.
	whole := vm.gcFull || vm.gcForced == gcForcedMajor || vm.mem.ReducingMemory() || vm.mem.ExternalDue()
	if vm.mem.Sweeping() && !whole && vm.gcForced == 0 && (!vm.mem.SweepStep() || !vm.mem.HeapPressure()) {
		return
	}
	finishing := vm.mem.Marking()
	switch {
	case finishing && whole:
		vm.dropMarking()
		finishing = false
	case finishing && vm.gcForced == 0:
		if !vm.mem.MarkEndDue() && !vm.markStep() {
			return
		}
	case !whole && vm.gcForced == 0 && !vm.minorDue() && vm.mem.MarkDue():
		vm.beginMarking()
		return
	}
	// No allocations since the last sweep and no pressure: skip the whole-live-set mark. Pressure
	// (which gcStress forces) never skips, nor does a collection reducing memory, whose sweep gives
	// back pages the last one kept.
	if !finishing && vm.mem.AllocsSinceSweep() == 0 && !vm.mem.HeapPressure() && !vm.mem.ReducingMemory() {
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
			vm.mem.DeferPacing()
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
	minor := !finishing && vm.minorDue()
	vm.gcForced = 0
	typ := GCMarkSweepCompact
	if minor {
		typ = GCMinorMarkSweep
	}
	if vm.gcObserver != nil {
		vm.gcObserver(true, typ)
	}
	vm.gcCycles++
	verify := minor && vm.gcVerify && vm.verifyDue()
	if verify {
		vm.verifyOldBits()
	}
	if !finishing {
		vm.beginCensuses()
		vm.beginRealmMark(!minor)
	}
	if minor {
		vm.mem.BeginMinor()
	} else {
		vm.mem.BeginCollection()
	}
	if finishing {
		vm.tracer.Finish()
	}
	vm.markRoots()
	if verify {
		vm.verifyMinor()
	}
	if finishing && vm.incVerify {
		vm.verifyMarking()
	}
	// Weak references see the finished mark: a FinalizationRegistry record whose target went unmarked
	// is collected here (and its cleanup job queued) before the sweep frees the target.
	vm.finRegWeakPass()
	vm.tracer.ClearDeadWeak()
	// A parked lowered activation owns cells above heapNext that only its inline bump path knows
	// about; reclaiming the bump region under it would hand that memory out twice (mem.SetNoShrink).
	vm.pruneMapIters()
	vm.mem.SetNoShrink(vm.gcLowered != nil)
	vm.retireRealms()
	vm.reclaimHostFuncs()
	if minor {
		vm.mem.SweepMinor()
	} else {
		vm.mem.Sweep()
	}
	vm.mem.SetNoShrink(false)
	vm.dropIdxMemo() // the memo's prototype ref may now name another cell
	// After the sweep, "in the census" means "still has a live cell": release every adopted off-arena
	// store that no longer does. The early-bail paths above need no equivalent — no mark means no
	// sweep means nothing died. A minor marking does not visit old buffers, so it takes no census.
	if !minor {
		vm.sabReconcile()
		vm.extReconcile()
		vm.mem.ExternalCollected()
	}
	vm.publishSweepGen() // refresh the ext-slot IC sweepGen guard
	vm.gcLowered = nil
	if vm.gcObserver != nil {
		vm.gcObserver(false, typ)
	}
}

// markRoots marks every root: VM intrinsics/symbols/globals, the module table, the microtask queue, the
// running generator frame, and every live stack-frame register. markReachable then closes over the
// transitive object graph, so this list IS the complete live-set seed.
func (vm *VM) markRoots() {
	vm.markRootSet()
	vm.markRemembered()
	vm.tracer.MarkEphemerons()
	for vm.markLiveRealms() {
		vm.tracer.MarkEphemerons()
	}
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
	// In a mark that may collect realms only the live ones are marked here; markLiveRealms marks the
	// others the mark reaches (realm_collect.go).
	if vm.realmSweep {
		vm.seedRealms()
	}
	for i := range vm.realmSaves {
		vm.markRealm(&vm.realmSaves[i].saved)
	}
	for _, r := range vm.realmsByGlobal {
		if vm.keepsRealm(r.realmID) {
			vm.markRealm(r)
		}
	}
	// Module table: scope objects (their property boxes cover declared globals) + namespace caches.
	// Const pools are pinned, their const strings/bigints individually pinned, so they need no marking;
	// the scope-object slot and global boxes are reached via the scope object above.
	for _, m := range vm.modules {
		if !m.dead && (!vm.realmSweep || vm.realmLive[vm.moduleRealm(m)]) {
			vm.markModule(m)
		}
	}
	// [[ModuleSource]] objects: cached per module RECORD (by resolved path), not per module table entry —
	// a source-phase request never registers its target module, so these are reachable from nowhere else.
	for _, src := range vm.moduleSources {
		vm.markReachable(src)
	}
	// Realm tagged-template cache: each frozen template object outlives any single evaluation.
	for key, ref := range vm.templateCache {
		if !vm.realmSweep || vm.realmLive[vm.moduleRealm(vm.modules[key>>32])] {
			vm.markObjRef(ref)
		}
	}
	for _, ref := range vm.objTemplates {
		vm.markObjRef(ref)
	}
	for _, v := range vm.hostRoots {
		vm.markReachable(v)
	}
	for _, v := range vm.hostLocals {
		vm.markReachable(v)
	}
	for _, e := range vm.entryArgs {
		for _, v := range e.args {
			vm.markReachable(v)
		}
	}
	for _, h := range vm.hostFrames {
		vm.markReachable(h.this)
		vm.markReachable(h.fnObj)
		if h.gen != 0 {
			vm.tracer.Mark(mem.Ref(h.gen))
			vm.markGeneratorFrame(h.gen)
		}
	}
	vm.markThrowSites() // compared by identity: a freed cell could come back as another value
	vm.markBirthSpill()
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
	vm.markReachable(vm.rejectCallback)
	for fn := range vm.callFrames {
		vm.markObjRef(fn)
	}
	vm.markSpareHandlers()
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
	for _, st := range vm.drains {
		if r := uint32(st.React); r != 0 {
			vm.markReaction(r)
		}
		// The handler stack an await's resume set aside, which only the drain holds while the body
		// runs, as an async call's charge holds its caller's (markAsyncCharge).
		if s := uint32(st.HStack); s != 0 {
			vm.tracer.Mark(mem.Ref(s))
		}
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
	// The gc extension's async collections' promises, which their posted tasks resolve.
	for _, a := range vm.gcAsync {
		vm.markReachable(vm.promiseObj(a.cell))
	}
	// Generator/async frames currently being DRIVEN (heap TagFrames, not on the stack) — EVERY level
	// of the nest, not just the innermost: curGen is only the top of this stack, and the outer levels
	// live in Go locals. See the genRoots field comment. Suspended generators nobody is driving are
	// reached through the object graph.
	for _, g := range vm.genRoots {
		vm.tracer.Mark(mem.Ref(g))
		vm.markGeneratorFrame(g)
	}
	for _, r := range vm.closeRoots {
		vm.markReachable(r.v)
	}
	// A kernel's run that machine code made again past a JavaScript call and that leaves the builtin
	// to Go (mem.HdrCorePending, docs/94) has its continuation frame popped: until Go takes the run
	// (takeCorePending), the call's answer and the builtin's first operand (Array.from's new array)
	// are only in the header words, and the host call's entry may collect first.
	if vm.mem.ReadUint32(mem.HdrCorePending) != 0 {
		vm.markReachable(value.FromPair(vm.mem.ReadSlot(mem.HdrCoreCallX)))
		vm.markReachable(value.FromPair(vm.mem.ReadSlot(mem.HdrCoreCallY)))
	}
	for _, v := range vm.args.buf[:vm.args.sp] {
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
		for _, c := range vm.gcLowered.Charges {
			vm.markAsyncCharge(mem.Ref(c))
		}
	}
	// The running handler stack, which an async body with a try runs on unpinned: only the header
	// names it while the body runs.
	vm.tracer.Mark(mem.Ref(vm.handlerStack()))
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

// verifyShift sets how often verifyDue checks a minor collection: once per 1<<verifyShift bytes of
// the heap a check marks, counted in minor collections.
const verifyShift = 18

// verifyDue reports whether this minor collection is checked: every one while the heap above the
// tenured prefix, which each check marks in full, is small, otherwise one in as many as it holds
// 1<<verifyShift bytes. The memory poisons what a sweep frees meanwhile, so a cell an unchecked
// minor collection freed although it was reachable is read as garbage.
func (vm *VM) verifyDue() bool {
	vm.verifySkipped++
	used := vm.mem.Used()
	if vm.verifySkipped < uint64((used-min(used, vm.mem.TenuredBytes()))>>verifyShift) {
		return false
	}
	vm.verifySkipped = 0
	return true
}

// verifyMinor checks the minor collection's marking (tests, genVerifyForTest), before its sweep:
// every cell a full marking from the roots reaches must be marked or pinned (heap.Tracer.VerifyMinor).
func (vm *VM) verifyMinor() {
	c, bad := vm.tracer.VerifyMinor(vm.markRoots)
	if !bad {
		return
	}
	h := vm.mem.Cell(c)
	msg := fmt.Sprintf("js: minor collection %d would free cell %d (tag %d, size %d), which the roots reach; marked holders:",
		vm.gcCycles, c, h.Tag, h.Size)
	for _, o := range vm.tracer.Holders(c, 4) {
		oh := vm.mem.Cell(o)
		msg += fmt.Sprintf(" %d (tag %d, flags %#x)", o, oh.Tag, oh.GCFlags)
	}
	panic(msg)
}

// verifyOldBits checks that every live cell's FlagOld is its being old (tests, genVerifyForTest).
func (vm *VM) verifyOldBits() {
	if c, bad := vm.mem.OldFlagMismatch(); bad {
		h := vm.mem.Cell(c)
		panic(fmt.Sprintf("js: cell %d (tag %d, flags %#x, marked %v) has an old bit that is not its generation",
			c, h.Tag, h.GCFlags, vm.mem.IsMarked(c)))
	}
}

// markRemembered re-traces every old cell the write barrier caught mutating since the last
// collection, and every TENURED one since tenure, so the young cells they now point at become
// reachable. Children are pushed by tag, mirroring markOne. An incremental mark re-traces only the
// tenured ones and those it marked (docs/83 §4): another old cell is traced if the mark reaches it.
func (vm *VM) markRemembered() {
	marking := vm.mem.Marking()
	for _, ref := range vm.mem.Remembered() {
		if marking && !vm.mem.IsTenured(ref) && !vm.mem.IsMarked(ref) {
			continue
		}
		switch vm.mem.Cell(mem.Ref(ref)).Tag {
		case value.TagObject:
			vm.markObjectBody(uint32(ref))
		case value.TagPropExt:
			vm.tracer.MarkExtBlockChain(uint32(ref))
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

// tenureBuiltins seals everything live right after builtin installation as the immortal heap
// prefix, so a collect stops re-marking the static builtin graph. Only sound BEFORE any user code
// runs: the lowered tiers' inline stores are exempt from the write barrier because nothing they can
// store into predates tenure. A second realm installs builtins mid-run (not a safe point), so
// tenure runs only once, from an empty stack.
func (vm *VM) tenureBuiltins() {
	if vm.mem.Tenured() || vm.hostCallDepth != 0 || vm.mem.StackUsed() != 0 {
		return
	}
	if vm.mem.Generational() {
		vm.mem.BeginCollection()
	}
	vm.tracer.Weak = vm.tracer.Weak[:0]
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
		if !vm.mem.Minor() {
			vm.sabCensusAdd(ref)
			vm.extCensusAdd(ref)
		}
	}
}
