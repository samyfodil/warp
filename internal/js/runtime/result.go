package runtime

import "github.com/samyfodil/warp/internal/value"

// makeResultLayouts interns the keys of every value.ResultKeys layout, once a VM, and gives the
// running realm the shape each layout's appends reach from its root, which its kernels make the
// objects with (value.ResultSlot).
func (vm *VM) makeResultLayouts() error {
	for l, keys := range value.ResultKeys {
		for i, k := range keys {
			if vm.resultKeys[l][i] != 0 {
				continue
			}
			ref, err := vm.internPropKey(k)
			if err != nil {
				return err
			}
			vm.resultKeys[l][i] = ref
		}
		s := vm.shapeRootFor(vm.objectProto, value.PlainCap(len(keys)))
		for i := 0; i < len(keys) && s != 0; i++ {
			s = vm.heap.ShapeChild(s, vm.resultKeys[l][i], value.DefaultDataAttrs&value.ShapeAttrMask)
		}
		vm.resultShapes[l] = s
	}
	return nil
}

// newResult is a new plain object of layout l (value.ResultKeys), its keys' data properties holding
// vals in order: CreateDataProperty on a fresh object, so no setter on the chain runs.
func (vm *VM) newResult(l int, vals ...value.Value) (value.Value, error) {
	obj, err := vm.newObjectCap(len(vals))
	if err != nil {
		return value.Undefined, err
	}
	if s := vm.resultShapes[l]; s != 0 || !vm.shapes {
		// The entries the appends would make, and the shape they would reach: the realm's for the
		// layout (none without shapes), as a kernel makes the object (kbuild's newResult).
		ref := obj.Ref()
		for i, v := range vals {
			off := value.ObjEntriesOff + i*value.PropEntrySize
			vm.heap.WriteCellValue(ref, off+value.PropValueOff, v)
			vm.writeU32(ref, off+value.PropNameOff, vm.resultKeys[l][i])
			vm.writeU32(ref, off+value.PropFlagsOff, value.DefaultDataAttrs)
		}
		vm.writeU32(ref, value.ObjCountOff, uint32(len(vals)))
		vm.writeU32(ref, value.ObjShapeOff, s)
		return obj, nil
	}
	for i, v := range vals {
		if err := vm.appendPropAt(obj.Ref(), vm.resultKeys[l][i], v, value.DefaultDataAttrs, uint32(i)); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}
