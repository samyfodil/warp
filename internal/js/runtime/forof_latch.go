package runtime

// The for-of latches across realms. The array and Map for-of fast paths trust three sticky facts —
// %Array.prototype%[@@iterator] / %ArrayIteratorPrototype%.next are pristine (forOfProtoPatched), the
// same for the Map pair (forOfMapProtoPatched), and no `return` is reachable from an iterator
// (iterReturnDefined) — and each realm's fast path trusts them about ITS OWN prototypes, which every
// realm records in its own identity table (realmFields.forOfMethodRefs).
//
// A WRITE CAN REACH A REALM'S PROTOTYPE WHILE ANOTHER REALM RUNS. Objects cross realms freely (a
// realm's Array.prototype handed to a function of another realm is an ordinary object there), so the
// latch sites cannot compare only against the RUNNING realm's prototypes: a patch made from realm B
// to realm A's %Array.prototype%[@@iterator] would go unlatched, and A's for-of would keep iterating
// by index past a user iterator. They compare against every realm's anchors.
//
// The flags stay VM-wide and every realm's mirror bits are set together: any realm's latch revokes
// every realm's fast path. That is conservative and keeps the bytecode oracle (the Go flag) and
// the lowered guard (the mirror bit of the realm it was lowered for) answering the same.

import "github.com/samyfodil/warp/internal/value"

// forOfAnchor is one realm's latch anchors: the prototypes whose change revokes that realm's for-of
// fast paths, and the two entry ADDRESSES (cellRef+entryOff) each protocol's latch watches. The
// Map half is zero when that realm's Map block did not arm. arrayChainPatched is the realm's array
// ToString cell (arraytostring.go).
type forOfAnchor struct {
	arrayProto, arrayIterProto, iteratorProto, objectProto uint32
	mapProto, mapIterProto                                 uint32
	setProto, setIterProto                                 uint32
	arrayProbes, mapProbes                                 [2]uint32
	setProbes                                              [3]uint32
	arrayChainPatched                                      bool
}

// addForOfAnchor records the running realm's anchors once its for-of table is complete, and brings
// its mirror bits level with latches already set by other realms.
func (vm *VM) addForOfAnchor() {
	t := &vm.forOfMethodRefs
	vm.forOfAnchors = append(vm.forOfAnchors, forOfAnchor{
		arrayProto: vm.arrayProto, arrayIterProto: vm.arrayIterProto,
		iteratorProto: vm.iteratorProto, objectProto: vm.objectProto,
		mapProto: t[value.ForOfMapProtoID], mapIterProto: t[value.ForOfMapIterProtoID],
		setProto: t[value.ForOfSetProtoID], setIterProto: t[value.ForOfSetIterProtoID],
		arrayProbes: [2]uint32{t[value.ForOfAPIterProbeID], t[value.ForOfIterNextProbeID]},
		mapProbes:   vm.forOfMapProbes,
		setProbes:   vm.forOfSetProbes,
	})
	an := &vm.forOfAnchors[len(vm.forOfAnchors)-1]
	vm.setObjFlag(vm.objectProto, value.ObjWatched) // %Array.prototype% already is; the array ToString cell watches both
	for _, a := range [...]uint32{an.arrayProbes[0], an.arrayProbes[1], an.mapProbes[0], an.mapProbes[1],
		an.setProbes[0], an.setProbes[1], an.setProbes[2]} {
		vm.watchEntry(a)
	}
	if vm.forOfProtoPatched {
		vm.markForOfProtoPatched()
	}
	if vm.forOfMapProtoPatched {
		vm.markForOfMapProtoPatched()
	}
	if vm.forOfSetProtoPatched {
		vm.markForOfSetProtoPatched()
	}
	if vm.iterReturnDefined {
		vm.markIterReturnDefined()
	}
}

// setObjFlag ORs bit into objRef's flags word (objRef 0 is skipped).
func (vm *VM) setObjFlag(objRef, bit uint32) {
	if objRef != 0 {
		vm.writeU32(objRef, value.ObjFlagsOff, vm.readU32(objRef, value.ObjFlagsOff)|bit)
		vm.shapeDemote(objRef)
	}
}

// entryWatchBit is entry address a's word and bit in vm.entryWatchBits.
func entryWatchBit(a uint32) (int, uint64) {
	b := a >> 3 & 1023
	return int(b >> 6), 1 << (b & 63)
}

// watchEntry adds entry address a to the filter setEntryValue tests before the realms' latches.
func (vm *VM) watchEntry(a uint32) {
	w, bit := entryWatchBit(a)
	vm.entryWatchBits[w] |= bit
}

// forOfAnchorWrite is setEntryValue's latch test against every realm's watched entry addresses (the
// running realm's are tested inline there first). Only reached once a second realm exists.
func (vm *VM) forOfAnchorWrite(a uint32) {
	for i := range vm.forOfAnchors {
		an := &vm.forOfAnchors[i]
		if a == an.arrayProbes[0] || a == an.arrayProbes[1] {
			vm.markForOfProtoPatched()
		}
		if a == an.mapProbes[0] || a == an.mapProbes[1] {
			vm.markForOfMapProtoPatched()
		}
		if a == an.setProbes[0] || a == an.setProbes[1] {
			vm.markForOfSetProtoPatched()
		}
		if a == an.setProbes[2] {
			vm.markIterSelfPatched()
		}
	}
}

// forOfArrayWatched reports whether objRef is any realm's %Array.prototype% or
// %ArrayIteratorPrototype% — where an accessor conversion or any delete can move or replace the array
// protocol's watched entries.
func (vm *VM) forOfArrayWatched(objRef uint32) bool {
	if objRef == 0 {
		return false
	}
	if objRef == vm.arrayProto || objRef == vm.arrayIterProto {
		return true
	}
	for i := range vm.forOfAnchors {
		if an := &vm.forOfAnchors[i]; objRef == an.arrayProto || objRef == an.arrayIterProto {
			return true
		}
	}
	return false
}

// forOfMapWatched reports whether objRef is one of the two objects whose entries the Map protocol
// latch watches (a recorded %Map.prototype% or %MapIteratorPrototype%), in any realm.
func (vm *VM) forOfMapWatched(objRef uint32) bool {
	if objRef == 0 {
		return false
	}
	if objRef == vm.forOfMethodRefs[value.ForOfMapProtoID] || objRef == vm.forOfMethodRefs[value.ForOfMapIterProtoID] {
		return true
	}
	for i := range vm.forOfAnchors {
		if an := &vm.forOfAnchors[i]; objRef == an.mapProto || objRef == an.mapIterProto {
			return true
		}
	}
	return false
}

// iterReturnWatched reports whether objRef is an object a for-of iterator's GetMethod(iterator,
// "return") can find a `return` on — %ArrayIteratorPrototype%, %MapIteratorPrototype%,
// %Iterator.prototype% or %Object.prototype% — in any realm.
func (vm *VM) iterReturnWatched(objRef uint32) bool {
	if objRef == 0 {
		return false
	}
	if objRef == vm.arrayIterProto || objRef == vm.iteratorProto || objRef == vm.objectProto ||
		objRef == vm.mapIterProto || objRef == vm.forOfMethodRefs[value.ForOfMapIterProtoID] {
		return true
	}
	for i := range vm.forOfAnchors {
		an := &vm.forOfAnchors[i]
		if objRef == an.arrayIterProto || objRef == an.iteratorProto || objRef == an.objectProto || objRef == an.mapIterProto {
			return true
		}
	}
	return false
}

// markIterReturnDefined latches "a `return` is reachable from a for-of iterator", which
// revokes the array (and Map) fast path's right to skip IteratorClose, in BOTH places that must
// see it: the Go flag forOfArrayFastEligible reads, and its in-mem mirror (the
// value.ObjIterReturnDefined bit) on every realm's %ArrayIteratorPrototype% and recorded
// %MapIteratorPrototype%, which the LOWERED entry guards read. Both are set-only. Called from
// objHashAfterAppend (the single own-property append choke point), from a reparenting
// [[SetPrototypeOf]], and from addForOfAnchor, so the mirror cannot lag a flag latched before a
// realm's prototypes existed.
func (vm *VM) markIterReturnDefined() {
	vm.iterReturnDefined = true
	vm.bumpForOfEpoch()
	vm.setObjFlag(vm.arrayIterProto, value.ObjIterReturnDefined)
	vm.setObjFlag(vm.forOfMethodRefs[value.ForOfMapIterProtoID], value.ObjIterReturnDefined)
	for i := range vm.forOfAnchors {
		vm.setObjFlag(vm.forOfAnchors[i].arrayIterProto, value.ObjIterReturnDefined)
		vm.setObjFlag(vm.forOfAnchors[i].mapIterProto, value.ObjIterReturnDefined)
	}
}

// markForOfProtoPatched latches "%Array.prototype%[@@iterator] or %ArrayIteratorPrototype%.next may
// no longer be the pristine intrinsic function" — see value.ObjForOfProtoPatched for the full
// invalidation list and soundness argument. Both halves (the Go flag forOfArrayFastEligible reads,
// and its in-mem mirror on every realm's %ArrayIteratorPrototype% the lowered entry guard reads) are
// set-only, same shape as markIterReturnDefined.
func (vm *VM) markForOfProtoPatched() {
	vm.forOfProtoPatched = true
	vm.bumpForOfEpoch()
	vm.setObjFlag(vm.arrayIterProto, value.ObjForOfProtoPatched)
	for i := range vm.forOfAnchors {
		vm.setObjFlag(vm.forOfAnchors[i].arrayIterProto, value.ObjForOfProtoPatched)
	}
}

// markForOfMapProtoPatched latches "%Map.prototype%[@@iterator] or %MapIteratorPrototype%.next may no
// longer be the pristine intrinsic" -- markForOfProtoPatched for the Map protocol, with its mirror bit
// (value.ObjForOfProtoPatched) on every realm's recorded %MapIteratorPrototype%. Set-only.
func (vm *VM) markForOfMapProtoPatched() {
	vm.forOfMapProtoPatched = true
	vm.setObjFlag(vm.forOfMethodRefs[value.ForOfMapIterProtoID], value.ObjForOfProtoPatched)
	for i := range vm.forOfAnchors {
		vm.setObjFlag(vm.forOfAnchors[i].mapIterProto, value.ObjForOfProtoPatched)
	}
}

// forOfSetWatched is forOfMapWatched for the Set protocol's two objects (a recorded %Set.prototype% or
// %SetIteratorPrototype%), in any realm.
func (vm *VM) forOfSetWatched(objRef uint32) bool {
	if objRef == 0 {
		return false
	}
	if objRef == vm.forOfMethodRefs[value.ForOfSetProtoID] || objRef == vm.forOfMethodRefs[value.ForOfSetIterProtoID] {
		return true
	}
	for i := range vm.forOfAnchors {
		if an := &vm.forOfAnchors[i]; objRef == an.setProto || objRef == an.setIterProto {
			return true
		}
	}
	return false
}

// markForOfSetProtoPatched latches "%Set.prototype%[@@iterator] or %SetIteratorPrototype%.next may no
// longer be the pristine intrinsic" -- markForOfMapProtoPatched for the Set protocol, its mirror bit
// (value.ObjForOfProtoPatched) on every realm's recorded %SetIteratorPrototype%. Set-only.
func (vm *VM) markForOfSetProtoPatched() {
	vm.forOfSetProtoPatched = true
	vm.setObjFlag(vm.forOfMethodRefs[value.ForOfSetIterProtoID], value.ObjForOfProtoPatched)
	for i := range vm.forOfAnchors {
		vm.setObjFlag(vm.forOfAnchors[i].setIterProto, value.ObjForOfProtoPatched)
	}
}

// forOfIterSelfWatched reports whether objRef is an object whose change can make GetIterator of a Map
// or Set iterator something other than the iterator itself: a recorded %Iterator.prototype% (its
// @@iterator), %MapIteratorPrototype% or %SetIteratorPrototype% (an own @@iterator, a new
// [[Prototype]]), in any realm.
func (vm *VM) forOfIterSelfWatched(objRef uint32) bool {
	if objRef == 0 {
		return false
	}
	t := &vm.forOfMethodRefs
	if t[value.ForOfSetProtoID] != 0 && (objRef == vm.iteratorProto || objRef == t[value.ForOfMapIterProtoID] || objRef == t[value.ForOfSetIterProtoID]) {
		return true
	}
	for i := range vm.forOfAnchors {
		if an := &vm.forOfAnchors[i]; an.setProto != 0 && (objRef == an.iteratorProto || objRef == an.mapIterProto || objRef == an.setIterProto) {
			return true
		}
	}
	return false
}

// markIterSelfPatched latches "GetIterator of a Map or Set iterator may no longer be the iterator
// itself" on both collection protocols' mirrors, which native code reads before answering it.
func (vm *VM) markIterSelfPatched() {
	vm.markForOfMapProtoPatched()
	vm.markForOfSetProtoPatched()
}
