package runtime

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// installArrayMethodTable records, per bytecode.ArrayMethod* id, the interned key and the function %Array.prototype%
// holds under it at install: the intrinsic OpArrayMethodGuard compares against. A builtin function is tenured, so the
// recorded ref can never name a later object. It also fills the lowered guard's words in the for-of table
// (value.ArrayMethodSlot), published by installForOfGuardTable.
func (vm *VM) installArrayMethodTable() error {
	for id, name := range bytecode.ArrayMethodNames {
		key, err := vm.internPropKey(name)
		if err != nil {
			return err
		}
		vm.arrayMethodKeys[id] = key
		cell, off, flags, found := vm.ownEntry(vm.arrayProto, key)
		if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 {
			continue
		}
		fn := vm.entryValue(cell, off)
		if !fn.IsObjectLike() || vm.entryRaw(cell, off).IsBox() {
			continue
		}
		vm.arrayMethodFns[id] = fn.Ref()
		vm.forOfMethodRefs[value.ArrayMethodSlot(id, value.ArrayMethodProbe)] = cell + uint32(off)
		vm.forOfMethodRefs[value.ArrayMethodSlot(id, value.ArrayMethodKey)] = key
		vm.forOfMethodRefs[value.ArrayMethodSlot(id, value.ArrayMethodFn)] = fn.Ref()
	}
	return nil
}

// arrayPlainLen is arr's length when reading every element in [0, length) runs no code (each slot present and plain),
// else -1, including sparse and dict arrays. Backs OpArrayPlainLen.
func (vm *VM) arrayPlainLen(arr value.Value) float64 {
	if !arr.IsObjectLike() {
		return -1
	}
	elems := vm.arrayElements(arr.Ref())
	if elems == 0 {
		return -1
	}
	n := vm.readU32(elems, value.ElemLengthOff)
	if n > vm.readU32(elems, value.ElemCapOff) {
		return -1
	}
	if vm.elemFmt(elems)&value.ElemFmtHoleyBit != 0 {
		for i := range n {
			if s := vm.rawSlot(elems, i); s.IsMissing() || s.IsElemDesc() {
				return -1
			}
		}
	}
	return float64(n)
}

// funcRuns reports whether v is an ordinary JS function (not bound, not a host builtin) with flat function id fn. Backs OpFuncIs.
func (vm *VM) funcRuns(v value.Value, fn uint32) bool {
	if v.Kind != value.KindFunction {
		return false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return false
	}
	return vm.readU32(cell, value.FuncTargetOff) == fn
}

// arrayMethodPristine reports whether reading method id off recv yields the intrinsic %Array.prototype%.<method> with no
// observable effect: a genuine Array with no own property of that name, [[Prototype]] %Array.prototype%, and the
// prototype's entry still a data property holding the intrinsic. Read live, no latch, and non-invoking. Backs
// OpArrayMethodGuard.
func (vm *VM) arrayMethodPristine(recv value.Value, id uint16) bool {
	if id >= bytecode.NumArrayMethods || recv.Kind != value.KindObject || vm.arrayProto == 0 {
		return false
	}
	fn, key := vm.arrayMethodFns[id], vm.arrayMethodKeys[id]
	if fn == 0 || key == 0 {
		return false
	}
	r := recv.Ref()
	if cell, _ := vm.arrayInternal(r); cell == 0 {
		return false
	}
	if vm.readU32(r, value.ObjProtoOff) != vm.arrayProto {
		return false
	}
	if _, _, _, own := vm.ownEntry(r, key); own {
		return false
	}
	cell, off, flags, found := vm.ownEntry(vm.arrayProto, key)
	if !found || flags&(value.PropAccessor|value.PropDeleted) != 0 {
		return false
	}
	v := vm.entryValue(cell, off)
	if !v.IsObjectLike() || v.Ref() != fn {
		return false
	}
	if bytecode.ArrayMethodSpecies(id) {
		// map and filter allocate with ArraySpeciesCreate, which reads O.constructor and C[@@species] (user-patchable). The inlined loop
		// uses OpArrayCreate, valid only when the species is proved default by the same proof as vm.arraySliceFold (terms d, e):
		// no own "constructor", the recorded [[Prototype]], its "constructor" still %Array%, and %Array%'s @@species still the
		// built-in getter. (The lowered guard asks for no own property at all, stricter.)
		ref := func(i int) uint32 { return vm.foldRef(bytecode.FoldRefSlot(bytecode.FoldArraySlice, i)) }
		ctorKey := ref(bytecode.SliceRefCtorKey)
		if ctorKey == 0 || vm.arrayProto != ref(bytecode.SliceRefArrayProto) {
			return false
		}
		if _, _, _, own := vm.ownEntry(r, ctorKey); own {
			return false
		}
		return vm.arraySpeciesDefaultFold()
	}
	return true
}

// arrayCreate is ArrayCreate(n) for OpArrayCreate: n must be a canonical uint32 Number, else RangeError. The array is
// vm.newArrayLen's, as hostArrayMap's default-species ArraySpeciesCreate returns.
func (vm *VM) arrayCreate(n value.Value) (value.Value, error) {
	if n.Kind != value.KindNumber {
		return vm.newArrayLen(-1)
	}
	f := n.Number()
	if u := uint32(f); float64(u) != f {
		return vm.newArrayLen(-1)
	}
	return vm.newArrayLen(int64(f))
}
