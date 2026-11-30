package runtime

import (
	"sort"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Sparse array element storage, a NumberDictionary (V8's dictionary elements). An array whose dense vector would be
// too sparse transitions to a TagArrayDict cell: an open-addressing hash table (index -> value + attribute flags), so
// memory is O(present) and the Array methods iterate present indices (dictSortedKeys). The object's internal ref points
// at either the dense TagElements or the sparse TagArrayDict; both share the `length` (offset 0) and array-flags
// (offset 8) header words.

const adInitCap = 8 // initial bucket count (a power of two)

// arrayDictMaxGap is V8's kMaxGap: a store this far beyond the dense capacity transitions to dictionary elements.
const arrayDictMaxGap = 1024

// convertToDict migrates a dense store to a sparse TagArrayDict, copying present slots with their attributes and
// repointing the object's internal ref. Length and length-writability are preserved; sparse-tail indices already named stay named.
func (vm *VM) convertToDict(objRef, elemsRef uint32) (uint32, error) {
	length := vm.readU32(elemsRef, value.ElemLengthOff)
	dict, err := vm.newArrayDict(length)
	if err != nil {
		return 0, err
	}
	vm.writeU32(dict, value.ADFlagsOff, vm.readU32(elemsRef, value.ElemFlagsOff))
	end := min(vm.readU32(elemsRef, value.ElemCapOff), length)
	for i := uint32(0); i < end; i++ {
		if vm.rawSlot(elemsRef, i).IsMissing() {
			continue
		}
		if dict, err = vm.dictSet(dict, i, vm.elemAt(elemsRef, i), vm.elemFlags(elemsRef, i)); err != nil {
			return 0, err
		}
	}
	vm.setObjInternal(objRef, dict)
	return dict, nil
}

// newArrayDict allocates a sparse dictionary store for an array of the given length; all buckets start empty.
func (vm *VM) newArrayDict(length uint32) (uint32, error) {
	cell, err := vm.mem.Alloc(value.TagArrayDict, value.ADBodySize(adInitCap))
	if err != nil {
		return 0, err
	}
	c := uint32(cell)
	vm.writeU32(c, value.ADLengthOff, length)
	vm.writeU32(c, value.ADCapOff, adInitCap)
	return c, nil
}

func (vm *VM) adKey(dictRef, i uint32) uint32 {
	return vm.readU32(dictRef, adBucketOff(i)+value.ADKeyOff)
}
func (vm *VM) adFlags(dictRef, i uint32) uint32 {
	return vm.readU32(dictRef, adBucketOff(i)+value.ADFlagOff)
}
func (vm *VM) adSetValue(dictRef, i uint32, v value.Value) {
	vm.mem.Barrier(mem.Ref(dictRef))
	vm.mem.WriteSlot(mem.Ref(dictRef)+mem.CellHeaderSize+mem.Ref(adBucketOff(i)+value.ADValueOff), v.Pair())
}

func adHash(idx, cap uint32) uint32 { return (idx * 2654435761) & (cap - 1) }

// dictFind returns the bucket holding idx (found=true), or the bucket idx should be inserted into — the
// first tombstone on its probe chain, else the terminating empty slot (found=false).
func (vm *VM) dictFind(dictRef, idx uint32) (bucket uint32, found bool) {
	capn := vm.readU32(dictRef, value.ADCapOff)
	h := adHash(idx, capn)
	firstFree, haveFree := uint32(0), false
	for i := uint32(0); i < capn; i++ {
		b := (h + i) & (capn - 1)
		switch vm.adState(dictRef, b) {
		case value.ADStateEmpty:
			if haveFree {
				return firstFree, false
			}
			return b, false
		case value.ADStateTomb:
			if !haveFree {
				firstFree, haveFree = b, true
			}
		default: // ADStateLive
			if vm.adKey(dictRef, b) == idx {
				return b, true
			}
		}
	}
	return firstFree, false // full of live+tombstone (rehash keeps load < 3/4, so unreached in practice)
}

func (vm *VM) dictHas(dictRef, idx uint32) bool {
	_, found := vm.dictFind(dictRef, idx)
	return found
}

func (vm *VM) dictGet(dictRef, idx uint32) (v value.Value, flags uint32, found bool) {
	b, ok := vm.dictFind(dictRef, idx)
	if !ok {
		return value.Undefined, 0, false
	}
	return vm.adValue(dictRef, b), vm.adFlags(dictRef, b), true
}

// dictSet inserts or updates idx, rehashing (x2) past 3/4 load. Returns the possibly reallocated dict ref; the caller must repoint the object's internal ref.
func (vm *VM) dictSet(dictRef, idx uint32, v value.Value, flags uint32) (uint32, error) {
	if b, found := vm.dictFind(dictRef, idx); found {
		vm.adSetValue(dictRef, b, v)
		vm.writeU32(dictRef, adBucketOff(b)+value.ADFlagOff, flags)
		return dictRef, nil
	}
	used, capn := vm.readU32(dictRef, value.ADUsedOff), vm.readU32(dictRef, value.ADCapOff)
	if (used+1)*4 >= capn*3 {
		var err error
		if dictRef, err = vm.dictRehash(dictRef, capn*2); err != nil {
			return 0, err
		}
	}
	b, _ := vm.dictFind(dictRef, idx)
	vm.writeU32(dictRef, adBucketOff(b)+value.ADKeyOff, idx)
	vm.writeU32(dictRef, adBucketOff(b)+value.ADStateOff, value.ADStateLive)
	vm.writeU32(dictRef, adBucketOff(b)+value.ADFlagOff, flags)
	vm.adSetValue(dictRef, b, v)
	vm.writeU32(dictRef, value.ADUsedOff, vm.readU32(dictRef, value.ADUsedOff)+1)
	return dictRef, nil
}

func (vm *VM) dictDelete(dictRef, idx uint32) bool {
	b, found := vm.dictFind(dictRef, idx)
	if !found {
		return false
	}
	vm.writeU32(dictRef, adBucketOff(b)+value.ADStateOff, value.ADStateTomb)
	vm.adSetValue(dictRef, b, value.Undefined)
	vm.writeU32(dictRef, value.ADUsedOff, vm.readU32(dictRef, value.ADUsedOff)-1)
	return true
}

// dictRehash reinserts every live entry into a newCap-bucket table (dropping tombstones), preserving the header.
func (vm *VM) dictRehash(dictRef, newCap uint32) (uint32, error) {
	cell, err := vm.mem.Alloc(value.TagArrayDict, value.ADBodySize(newCap))
	if err != nil {
		return 0, err
	}
	nc := uint32(cell)
	vm.writeU32(nc, value.ADLengthOff, vm.readU32(dictRef, value.ADLengthOff))
	vm.writeU32(nc, value.ADFlagsOff, vm.readU32(dictRef, value.ADFlagsOff))
	vm.writeU32(nc, value.ADCapOff, newCap)
	oldCap := vm.readU32(dictRef, value.ADCapOff)
	for i := uint32(0); i < oldCap; i++ {
		if vm.adState(dictRef, i) != value.ADStateLive {
			continue
		}
		if nc, err = vm.dictSet(nc, vm.adKey(dictRef, i), vm.adValue(dictRef, i), vm.adFlags(dictRef, i)); err != nil {
			return 0, err
		}
	}
	return nc, nil
}

// dictSortedKeys returns the live array indices in ascending order.
func (vm *VM) dictSortedKeys(dictRef uint32) []uint32 {
	capn := vm.readU32(dictRef, value.ADCapOff)
	keys := make([]uint32, 0, vm.readU32(dictRef, value.ADUsedOff))
	for i := uint32(0); i < capn; i++ {
		if vm.adState(dictRef, i) == value.ADStateLive {
			keys = append(keys, vm.adKey(dictRef, i))
		}
	}
	sort.Slice(keys, func(a, b int) bool { return keys[a] < keys[b] })
	return keys
}
