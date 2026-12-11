package runtime

import (
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/value"
)

// Property-name hash index (TagPropHash): an open-addressing table mapping an interned property-name
// ref to the (cell, body-offset) of its entry, so ownEntry is O(1) on objects with many properties.
// Entries are not moved (the index is a side structure), so lowered fast paths are unaffected; only
// the VM-tier ownEntry consults it. The object's first extension cell points at it (heap.HashRef, 0 =
// none); small objects never build one.
//
// A delete on an indexed object tombstones the entry in place and leaves the slot stale:
// objHashLookup verifies each match against the entry and probes past a failed verify, and phPut
// reuses a stale slot for the same name. A delete that compacts entries rebuilds the index.

// propHashThreshold is the property count at which an object gets an index (heap.PropHashThreshold).
const propHashThreshold = heap.PropHashThreshold

func (vm *VM) objHashLookup(hashRef, nameRef, skipFlags uint32) (cellRef uint32, eOff int, found bool) {
	return vm.heap.ObjHashLookup(hashRef, nameRef, skipFlags)
}

func (vm *VM) objHashInsert(hashRef, keyRef, cellRef uint32, eOff int) (uint32, error) {
	return vm.heap.ObjHashInsert(hashRef, keyRef, cellRef, eOff)
}

func (vm *VM) objHashBuild(objRef uint32) error { return vm.heap.ObjHashBuild(objRef) }

// objHashAfterAppend maintains the property index after an entry keyRef was appended at (cellRef, eOff),
// bringing the object's property count to newCount. An existing index gets the entry inserted; an
// index-less object that crossed the threshold gets one built. A failed build is non-fatal below the
// threshold (ownEntry falls back to the linear scan). Past it an index is required and the error is
// returned: continuing without one made a nearly-full arena quadratic, and refusing yields the
// catchable ErrOutOfMemory the arena contract promises.
func (vm *VM) objHashAfterAppend(objRef, keyRef, cellRef uint32, eOff int, newCount uint32) error {
	if vm.objInternal(objRef) != 0 {
		vm.bumpForOfEpoch()
	}
	// A `return` on %ArrayIteratorPrototype%, %IteratorPrototype% or %Object.prototype% defeats the
	// for-of array fast path's right to skip IteratorClose, so latch it. This is the single choke
	// point of own-property append; the keyRef test short-circuits.
	if keyRef == vm.returnKey && keyRef != 0 && vm.iterReturnWatched(objRef) {
		vm.markIterReturnDefined()
	}
	// An own @@iterator on %MapIteratorPrototype% or %SetIteratorPrototype% shadows the one a
	// collection iterator's GetIterator reads (%Iterator.prototype%'s).
	if keyRef == vm.symIterator && keyRef != 0 && vm.forOfIterSelfWatched(objRef) {
		vm.markIterSelfPatched()
	}
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched != 0 {
		vm.noteArrayChainKey(objRef, keyRef)
	}
	if vm.taGetterKey(keyRef) {
		vm.noteTALength(objRef)
	}
	// Protector for the `arr.push(x)` fold: this is the single choke point of NEW named-entry
	// appends, so it records that an object has ever gained a canonical array-index named property
	// (read on %Object.prototype% by the fold's inherited-index guard). Set-only, never cleared on
	// delete. A symbol key is never an index, and ReadString on a symbol cell would be garbage.
	if !vm.isSymbolKey(keyRef) {
		if _, ok := canonicalIndexString(vm.keyIndexName(keyRef)); ok {
			vm.writeU32(objRef, value.ObjFlagsOff, vm.readU32(objRef, value.ObjFlagsOff)|value.ObjHasIndexedEntry)
			vm.dropIdxMemo()
		}
	}
	vm.heap.ShapeAppended(objRef, keyRef, cellRef, eOff, newCount, vm.appendRoot(objRef, newCount))
	return vm.heap.IndexAppended(objRef, keyRef, cellRef, eOff, newCount)
}

// objHashAfterMutation rebuilds an object's index (if any) after a structural change that moved
// entries, which makes the stored (cell, offset) locators stale.
func (vm *VM) objHashAfterMutation(objRef uint32) {
	if vm.heap.HashRef(objRef) != 0 {
		_ = vm.objHashBuild(objRef)
	}
}
