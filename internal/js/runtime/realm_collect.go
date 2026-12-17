package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A realm is collected as a cell is: it lives while its global object or one of its functions is
// reachable, or while code runs in it (the running realm, the callers parked in realmSaves, and those
// Go set aside with holdRealm). The main realm and the realms past the numbers (realmNoDirect) always
// live. An object needs nothing more: what it inherits is reached through its [[Prototype]], and an
// object has no [[Realm]] of its own, only a function has.
//
// A full mark finds the live realms: the roots mark the seeded ones, the tracer notes the realm of
// each function it marks (noteFuncRealm), and markLiveRealms marks every realm so reached, with its
// modules, until no other is (with the ephemerons, since a WeakMap value may hold one). A minor mark
// keeps every realm. A collected realm's number is given to a later realm, and its modules stay in
// the table, dead: a function value names its code by a flat id, and those ids are never given again.

// beginRealmMark readies a mark: full is a mark that may collect realms.
func (vm *VM) beginRealmMark(full bool) {
	vm.realmSweep = full && len(vm.realmsByGlobal) > 1
	if !vm.realmSweep {
		vm.tracer.FuncCell = nil
		return
	}
	clear(vm.realmLive[:])
	clear(vm.realmReached[:])
	vm.tracer.FuncCell = vm.noteFuncRealm
}

// seedRealms marks live the realms that are so whatever the mark reaches: those running or set
// aside, and those whose builtins are in the tenured prefix, which the mark does not trace.
func (vm *VM) seedRealms() {
	vm.realmLive[0], vm.realmLive[realmNoDirect] = true, true
	vm.realmLive[vm.realmID] = true
	for g, r := range vm.realmsByGlobal {
		if vm.mem.IsTenured(mem.Ref(g)) {
			vm.realmLive[r.realmID] = true
		}
	}
	for i := range vm.realmSaves {
		vm.realmLive[vm.realmSaves[i].saved.realmID] = true
	}
	for _, id := range vm.heldRealms {
		vm.realmLive[id] = true
	}
}

// keepsRealm reports whether a mark marks what realm id holds: every realm's but in a mark that may
// collect realms, where only a live one's.
func (vm *VM) keepsRealm(id uint8) bool { return !vm.realmSweep || vm.realmLive[id] }

// noteFuncRealm notes the realm of the function whose cell the tracer marked: a JS function's is its
// module's, a host function's the number stamped on it.
func (vm *VM) noteFuncRealm(cell uint32) {
	switch vm.readU32(cell, value.FuncKindOff) {
	case value.FuncKindJS:
		if mid := int(vm.fnRefMid(vm.readU32(cell, value.FuncTargetOff))); mid < len(vm.modules) {
			vm.realmReached[vm.moduleRealm(vm.modules[mid])] = true
		}
	case value.FuncKindHost:
		if s := vm.readU32(cell, value.FuncFlagsOff) >> value.FuncFlagRealmShift & 0xFF; s != 0 {
			vm.realmReached[s-1] = true
		}
	}
}

// moduleRealm is the number of the realm module m's code belongs to.
func (vm *VM) moduleRealm(m *module) uint8 {
	if !m.realmKnown {
		id := vm.realmIDOf(m)
		if id == realmNoDirect && vm.realmsByGlobal[m.scopeObj] == nil {
			return id // its realm may not be registered yet (CreateRealm's own install)
		}
		m.realm, m.realmKnown = id, true
	}
	return m.realm
}

// markModule marks what module m holds for as long as the module is loaded.
func (vm *VM) markModule(m *module) {
	vm.markObjRef(m.scopeObj)
	vm.markReachable(m.namespace)
	vm.markReachable(m.deferredNs) // [[DeferredNamespace]]: cached per module, so it outlives every binding
	vm.markReachable(m.evalPromise)
	vm.markReachable(m.topLevel)
	vm.markReachable(m.evalError) // [[EvaluationError]]: re-thrown by every later import
	vm.markReachable(m.hostDefined)
	vm.markObjRef(m.metaObj) // the lazily-created import.meta object
	vm.markEnv(m.envRef)     // the Module Environment Record (0 until the module is linked)
	for _, box := range m.placeholders {
		vm.markReachable(value.NewBox(box))
	}
}

// markLiveRealms marks each realm the mark has reached but not yet marked, with its modules and
// their template objects, and reports whether there was one.
func (vm *VM) markLiveRealms() bool {
	if !vm.realmSweep {
		return false
	}
	var found [256]bool
	some := false
	for _, r := range vm.realmsByGlobal {
		id := r.realmID
		if vm.realmLive[id] || !vm.realmReached[id] && !vm.tracer.Marked(mem.Ref(r.globalObj)) {
			continue
		}
		vm.realmLive[id], found[id], some = true, true, true
		vm.markRealm(r)
	}
	if !some {
		return false
	}
	for _, m := range vm.modules {
		if !m.dead && found[vm.moduleRealm(m)] {
			vm.markModule(m)
		}
	}
	for key, ref := range vm.templateCache {
		if m := vm.modules[key>>32]; !m.dead && found[vm.moduleRealm(m)] {
			vm.markObjRef(ref)
		}
	}
	return true
}

// retireRealms forgets every realm the mark found dead, before the sweep frees its cells.
func (vm *VM) retireRealms() {
	if !vm.realmSweep {
		return
	}
	vm.realmSweep, vm.tracer.FuncCell = false, nil
	var dead [256]bool
	some := false
	for g, r := range vm.realmsByGlobal {
		if id := r.realmID; !vm.realmLive[id] {
			dead[id], some = true, true
			vm.retireRealm(g, r)
		}
	}
	if !some {
		return
	}
	for _, m := range vm.modules {
		if !m.dead && dead[vm.moduleRealm(m)] {
			vm.retireModule(m)
		}
	}
	for key := range vm.templateCache {
		if vm.modules[key>>32].dead {
			delete(vm.templateCache, key)
		}
	}
	for key, mid := range vm.evalMod {
		if vm.modules[mid].dead {
			delete(vm.evalMod, key)
		}
	}
	for art, mid := range vm.moduleByArt {
		if vm.modules[mid].dead {
			delete(vm.moduleByArt, art)
		}
	}
}

// retireRealm forgets realm r, whose global is g: every table that names it by its cells, which the
// sweep may give to new objects, and its number, which CreateRealm may give again.
func (vm *VM) retireRealm(g uint32, r *realmFields) {
	id := r.realmID
	delete(vm.realmsByGlobal, g)
	delete(vm.codeGenDisallowed, g)
	for p, pg := range vm.realmByFuncProto {
		if pg == g {
			delete(vm.realmByFuncProto, p)
		}
	}
	for h, e := range vm.interceptors {
		if !e.object && e.global == g {
			delete(vm.interceptors, h)
		}
	}
	vm.forOfAnchors = slices.DeleteFunc(vm.forOfAnchors, func(a forOfAnchor) bool { return a.arrayProto == r.arrayProto })
	vm.realmRecs[id] = nil
	e := int(vm.realmTab) + mem.CellHeaderSize + int(id)*realmTabEntry
	clear(vm.mem.Bytes()[e : e+realmTabEntry])
	vm.realmFreeIDs = append(vm.realmFreeIDs, id)
}

// retireModule leaves module m dead: nothing of it is marked again, no lookup finds it, and what
// it holds outside the cells the sweep frees goes: its functions' machine code and native table
// entries, their second-tier state, and the cells pinned for it alone. Its artifact stays, for the
// stack traces that name its functions.
func (vm *VM) retireModule(m *module) {
	m.dead = true
	m.scopeObj, m.metaObj, m.envRef, m.placeholders = 0, 0, 0, nil
	m.namespace, m.deferredNs, m.evalPromise, m.topLevel, m.evalError, m.hostDefined =
		value.Undefined, value.Undefined, value.Undefined, value.Undefined, value.Undefined, value.Undefined
	for _, c := range m.pins {
		vm.heap.UnregisterShapeRefs(c)
		vm.mem.Unpin(mem.Ref(c))
	}
	m.pins, m.siteCells, m.callSites, m.litPlans = nil, nil, nil, nil
	m.constsRef, m.icRef, m.gcacheRef = 0, 0, 0
	lo, hi := int(m.fnBase), int(m.fnBase)+len(m.art.Funcs)
	for idx := lo; idx < hi; idx++ {
		vm.releaseFnCode(idx)
	}
	if vm.modules[vm.curMid] == m {
		vm.constsRef, vm.icRef = 0, 0
	}
}

// pinOwned pins cell for the module buildModule is building, which unpins it when it dies.
func (vm *VM) pinOwned(cell mem.Ref) {
	vm.mem.Pin(cell)
	if vm.ownPins != nil {
		*vm.ownPins = append(*vm.ownPins, uint32(cell))
	}
}

// holdRealm is the running realm, for restoreRealm to make running again once Go code has run
// another: it stays live until then, as a realm a frame runs in does. calleeRealmSwitch holds the
// caller's realm the same way.
func (vm *VM) holdRealm() realmFields {
	vm.heldRealms = append(vm.heldRealms, vm.realmID)
	return vm.saveRealm()
}

// restoreRealm makes the realm holdRealm set aside the running one again.
func (vm *VM) restoreRealm(saved *realmFields) {
	vm.releaseRealm(saved.realmID)
	vm.loadRealm(saved)
}

// releaseRealm ends the latest hold of realm id. Holds end in the order they began but for a host
// call's, which a later step ends, so the latest hold of id is looked for rather than assumed last.
func (vm *VM) releaseRealm(id uint8) {
	for i := len(vm.heldRealms) - 1; i >= 0; i-- {
		if vm.heldRealms[i] == id {
			vm.heldRealms = slices.Delete(vm.heldRealms, i, i+1)
			return
		}
	}
}

// giveBackRealmID returns number id, taken for a realm CreateRealm could not finish, for a later one.
func (vm *VM) giveBackRealmID(id uint8) {
	if id != realmNoDirect {
		vm.realmFreeIDs = append(vm.realmFreeIDs, id)
	}
}
