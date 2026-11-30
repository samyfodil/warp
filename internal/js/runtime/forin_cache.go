package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// fillEnumCache records keys, the array vm.enumKeys just built for src, in slot of the for-in enum
// cache (value.EnumCacheSlots, published at Artifact.EnumCacheConst), so the next lowered ENUMKEYS at
// that site can hand the SAME array out without leaving native code (compile.lowerEnumKeysCached).
//
// The cache is a hint, not a proof. The lowered arm re-proves on every use that the array is exactly
// what enumKeys would build for the object in front of it (its own entries, one by one, against the
// array's elements, and a prototype chain that contributes no enumerable key), so what is cached here
// only decides how often the arm hits. It is filled only where it CAN hit: a plain object whose every
// entry became a key (the arm walks the extension chain, so the object's size does not matter). Anything else leaves the slot
// alone, so a site that alternates between a cacheable object and another keeps the useful entry.
//
// The array is never written after enumKeys returns — the for-in loop only reads its length and its
// elements, and no script can name it — so two loops sharing it (recursion, a generator, two objects
// with the same keys) see the same immutable key list. The cell is untraced; markRoots marks each
// array held here, which is what keeps a cached array alive between two loops.
func (vm *VM) fillEnumCache(slotF float64, src, keys value.Value) {
	if vm.enumCacheRef == 0 || slotF < 0 || slotF >= value.EnumCacheSlots || slotF != float64(int(slotF)) {
		return
	}
	if src.Kind != value.KindObject || !keys.IsObject() {
		return
	}
	o := src.Ref()
	if vm.objInternal(o) != 0 {
		return
	}
	count := vm.readU32(o, value.ObjCountOff)
	elems := vm.arrayElements(keys.Ref())
	if elems == 0 || vm.readU32(elems, value.ElemLengthOff) != count {
		return
	}
	vm.mem.WriteU32(mem.Ref(vm.enumCacheRef), int(slotF)*4, keys.Ref())
}

// markEnumCache marks every key array the enum cache holds (see fillEnumCache).
func (vm *VM) markEnumCache() {
	if vm.enumCacheRef == 0 {
		return
	}
	for i := 0; i < value.EnumCacheSlots; i++ {
		vm.markObjRef(vm.mem.ReadU32(mem.Ref(vm.enumCacheRef), i*4))
	}
}
