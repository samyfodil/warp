package runtime

// The Map for-of fast path, VM side: the bytecode tier's ORACLE for OpForOfMapGuard, OpMapIterNext and
// OpMapEntryKV (the lowered forms live in internal/compile/lower_mapforof.go and must answer exactly
// what these answer), plus IteratorClose for the MapIterator the fast path never built.
//
// The compiler emits the path for a for-of whose source it predicts is a Map (compiler.go's
// forOfSourceIsMapHint); the prediction only picks which fast path to emit, and the guard is the proof.
// Under the guard, `for (x of m) body` is
//
//	n = 0
//	loop: n = OpMapIterNext(m, n)      -- %MapIteratorPrototype%.next's scan, [[MapNextIndex]] after it
//	      if n == 0: done
//	      k, v = OpMapEntryKV(m, n)    -- entry n-1
//	      x = [k, v]                   -- CreateArrayFromList, an ordinary array literal
//	      body; goto loop
//
// which is vm.collectionIteratorNext step for step: the iterator holds the Map OBJECT and re-reads its
// table, `used` and each key every step, so entries appended by the body are visited, entries deleted
// (tombstoned) or cleared before their turn are skipped, and a grow -- which repoints the object's
// internal cell -- is transparent: the guard marks the table value.HTFastIterated, so its grows copy
// the data region with its indices unchanged (n is in a register, where no grow could move it).

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// forOfMapFastEligible reports whether `for (x of src)` over src is exactly the pristine intrinsic
// Map-entries protocol, so the fast loop may skip GetIterator, next() and (while no `return` is
// reachable) IteratorClose. Non-invoking, never throws. Backs OpForOfMapGuard and SvcForOfMapFast. A
// yes marks the Map's table value.HTFastIterated: the loop's index is a bare register.
//
// Term for term, the steps it stands in for:
//
//	GetMethod(src, @@iterator)     src is an ordinary object (a genuine Map: its internal cell is a
//	                               TagMapTable) with no own @@iterator, whose [[Prototype]] is the
//	                               RECORDED %Map.prototype%, whose @@iterator entry is still the
//	                               intrinsic %Map.prototype.entries% (!forOfMapProtoPatched)
//	Call(entries, src)             CreateMapIterator(src, key+value): RequireInternalSlot holds (the
//	                               tag), and nothing it does is observable
//	GetV(iterator, "next")         a fresh MapIterator has no own `next`, so this reads
//	                               %MapIteratorPrototype%.next, still the intrinsic (the same latch)
//	IteratorClose's GetMethod      no `return` on %MapIteratorPrototype%, %Iterator.prototype% or
//	  (iterator, "return")         %Object.prototype% (!iterReturnDefined), and that chain is still
//	                               exactly those objects
//
// The latches are the array fast path's (value.ObjForOfProtoPatched's invalidation list, extended to
// the two Map entries; iterReturnDefined, extended to %MapIteratorPrototype%). The recorded refs are
// the RUNNING realm's (each realm records its own block), so a Map of another realm fails the
// [[Prototype]] term and takes the protocol; the latch sites watch every realm's recorded refs.
func (vm *VM) forOfMapFastEligible(src value.Value) bool {
	t := &vm.forOfMethodRefs
	mapProto, mapIterProto := t[value.ForOfMapProtoID], t[value.ForOfMapIterProtoID]
	if mapProto == 0 || vm.symIterator == 0 || !src.IsObjectLike() {
		return false // the block is armed all-or-nothing
	}
	r := src.Ref()
	if cell := vm.objInternal(r); cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagMapTable {
		return false
	}
	if _, _, _, own := vm.ownEntry(r, vm.symIterator); own {
		return false
	}
	if vm.readU32(r, value.ObjProtoOff) != mapProto {
		return false
	}
	if vm.forOfMapProtoPatched || vm.iterReturnDefined {
		return false
	}
	for o := vm.readU32(mapIterProto, value.ObjProtoOff); o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if o != t[value.ForOfMapIterUpID] && o != t[value.ForOfMapObjectProtoID] {
			return false // reparented onto something unvetted
		}
	}
	vm.mem.Cell(mem.Ref(vm.objInternal(r))).Aux |= value.HTFastIterated // the loop's index must stay put
	return true
}

// mapTableOf is src's Map table, or 0 when src is not a genuine Map.
func (vm *VM) mapTableOf(src value.Value) uint32 {
	if !src.IsObjectLike() {
		return 0
	}
	cell := vm.objInternal(src.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagMapTable {
		return 0
	}
	return cell
}

// mapIterAdvance is OpMapIterNext: 1 + the first live data index >= from in src's CURRENT table,
// below its CURRENT `used`, or 0 when there is none -- collectionIteratorNext's scan, where the answer
// is the [[MapNextIndex]] it stores on a hit.
func (vm *VM) mapIterAdvance(src, from value.Value) value.Value {
	table := vm.mapTableOf(src)
	if table == 0 || !from.IsNumber() {
		return value.Number(0)
	}
	f := from.Number()
	if !(f >= 0) {
		return value.Number(0)
	}
	g := vm.geometry(table)
	used := vm.readU32(g.Ref, value.HTUsedOff)
	if f >= float64(used) {
		return value.Number(0)
	}
	for idx := uint32(f); idx < used; idx++ {
		if !vm.htKey(g.Ref, g.DataBase, g.Stride, idx).IsMissing() {
			return value.Number(float64(idx + 1))
		}
	}
	return value.Number(0)
}

// mapEntryKV is OpMapEntryKV: the key and value of src's entry next-1, or two undefineds when that is
// not a live entry of a genuine Map.
func (vm *VM) mapEntryKV(src, next value.Value) (key, val value.Value) {
	table := vm.mapTableOf(src)
	if table == 0 || !next.IsNumber() {
		return value.Undefined, value.Undefined
	}
	f := next.Number()
	g := vm.geometry(table)
	if !(f >= 1) || f > float64(vm.readU32(g.Ref, value.HTUsedOff)) || g.Stride != mapStride {
		return value.Undefined, value.Undefined
	}
	idx := uint32(f) - 1
	k := vm.htKey(g.Ref, g.DataBase, g.Stride, idx)
	if k.IsMissing() {
		return value.Undefined, value.Undefined
	}
	return k, vm.htValue(g.Ref, g.DataBase, g.Stride, idx)
}

// closeElidedForOfIterator is IteratorClose for the iterator a for-of fast path elided, dispatched on
// the source: a Map's loop register holds [[MapNextIndex]] itself (OpMapIterNext's answer), an array
// loop's the index of the element being processed, [[ArrayLikeNextIndex]] - 1. Each fast path's source
// register holds the object its own guard proved, for the whole loop, so the tag decides exactly.
func (vm *VM) closeElidedForOfIterator(src value.Value, reg float64, throwCompletion bool) error {
	if !vm.iterReturnDefined {
		return nil
	}
	if vm.mapTableOf(src) != 0 {
		return vm.closeElidedMapIterator(src, uint32(reg), throwCompletion)
	}
	return vm.closeElidedArrayIterator(src, uint32(reg)+1, throwCompletion)
}

// closeElidedMapIterator is closeElidedArrayIterator for the Map fast path: free until the sticky
// iterReturnDefined latch is set, and then a real MapIterator over src at [[MapNextIndex]] = next,
// closed with the given completion. Rooted for the close: return() runs user JS, which can collect.
func (vm *VM) closeElidedMapIterator(src value.Value, next uint32, throwCompletion bool) error {
	if !vm.iterReturnDefined || !src.IsObjectLike() {
		return nil
	}
	vm.closeRoots = append(vm.closeRoots, src)
	defer func() { vm.closeRoots = vm.closeRoots[:len(vm.closeRoots)-1] }()
	iter, err := vm.collectionIterator(src, value.TagMapTable, "Map.prototype.entries", iterEntries)
	if err != nil {
		return err
	}
	vm.closeRoots[len(vm.closeRoots)-1] = iter // the iterator holds src in a private slot, so it roots it
	if idxBox, ok := vm.privateEntry(iter.Ref(), vm.mustKey(mapIterSlots.index)); ok {
		vm.writeBox(idxBox, value.Number(float64(next)))
	}
	if throwCompletion {
		return vm.iterCloseThrowCompletion(iter)
	}
	return vm.iterClose(iter)
}

// installForOfMapBlock records the running realm's Map for-of guard block (value.ForOfMapProtoID..)
// and the two latch-watched entry addresses (per realm, like the rest of the for-of table; the latch
// sites watch every realm's — forof_latch.go). Runs from installForOfGuardTable, after installIteratorHelpers has reparented
// %MapIteratorPrototype% onto %Iterator.prototype%. No script has run yet, so the recorded entries hold
// the intrinsics; they are required to be plain data properties holding functions, or the block stays
// zero (unarmed) and every Map for-of takes the protocol.
func (vm *VM) installForOfMapBlock() {
	for _, o := range []uint32{vm.mapProto, vm.mapIterProto} { // their entries are latch-watched
		if o != 0 {
			vm.writeU32(o, value.ObjFlagsOff, vm.readU32(o, value.ObjFlagsOff)|value.ObjWatched)
			vm.shapeDemote(o)
		}
	}
	entry := func(objRef, keyRef uint32) uint32 {
		if objRef == 0 || keyRef == 0 {
			return 0
		}
		cell, off, flags, found := vm.ownEntry(objRef, keyRef)
		if !found || flags&(value.PropAccessor|value.PropPrivate|value.PropDeleted) != 0 ||
			vm.entryRaw(cell, off).IsBox() || !vm.entryValue(cell, off).IsFunction() {
			return 0
		}
		return cell + uint32(off)
	}
	iterProbe := entry(vm.mapProto, vm.symIterator)
	nextProbe := entry(vm.mapIterProto, vm.nextKeyRef())
	block := [4]uint32{vm.mapProto, vm.mapIterProto, vm.iteratorProto, vm.objectProto}
	if iterProbe == 0 || nextProbe == 0 || vm.readU32(vm.mapIterProto, value.ObjProtoOff) != vm.iteratorProto ||
		vm.readU32(vm.iteratorProto, value.ObjProtoOff) != vm.objectProto {
		return
	}
	for _, v := range block {
		if v == 0 {
			return
		}
	}
	vm.forOfMapProbes = [2]uint32{iterProbe, nextProbe}
	for i, v := range block {
		vm.forOfMethodRefs[value.ForOfMapProtoID+i] = v
	}
}

// installForOfSetBlock records the Set protocol's block (value.ForOfSetProtoID..) for native code that
// reads a Set's keys in place of CreateSetIterator and %SetIteratorPrototype%.next: %Set.prototype%,
// whose @@iterator entry, and %SetIteratorPrototype%, whose next entry, the latch watches (setEntryValue
// on the probe addresses, an accessor conversion or a delete on either object). It also watches
// %Iterator.prototype%'s @@iterator entry, which with no own @@iterator on either collection iterator
// prototype (forOfIterSelfWatched) makes GetIterator of a Map or Set iterator the iterator itself;
// that latch trips both collection protocols (markIterSelfPatched). The entries are required to be
// plain data properties holding functions, or the block stays zero (unarmed). Runs from
// installForOfGuardTable, before the realm's anchors are added.
func (vm *VM) installForOfSetBlock() {
	for _, o := range []uint32{vm.setProto, vm.setIterProto, vm.iteratorProto} { // their entries are latch-watched
		if o != 0 {
			vm.writeU32(o, value.ObjFlagsOff, vm.readU32(o, value.ObjFlagsOff)|value.ObjWatched)
			vm.shapeDemote(o)
		}
	}
	entry := func(objRef, keyRef uint32) uint32 {
		if objRef == 0 || keyRef == 0 {
			return 0
		}
		cell, off, flags, found := vm.ownEntry(objRef, keyRef)
		if !found || flags&(value.PropAccessor|value.PropPrivate|value.PropDeleted) != 0 ||
			vm.entryRaw(cell, off).IsBox() || !vm.entryValue(cell, off).IsFunction() {
			return 0
		}
		return cell + uint32(off)
	}
	iterProbe := entry(vm.setProto, vm.symIterator)
	nextProbe := entry(vm.setIterProto, vm.nextKeyRef())
	selfProbe := entry(vm.iteratorProto, vm.symIterator)
	if iterProbe == 0 || nextProbe == 0 || selfProbe == 0 {
		return
	}
	vm.forOfSetProbes = [3]uint32{iterProbe, nextProbe, selfProbe}
	vm.forOfMethodRefs[value.ForOfSetProtoID] = vm.setProto
	vm.forOfMethodRefs[value.ForOfSetIterProtoID] = vm.setIterProto
}
