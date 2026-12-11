//go:build (!amd64 && !arm64) || coreoracle

package runtime

import "github.com/samyfodil/warp/internal/value"

// The Go bodies of the Map, Set, WeakMap and WeakSet methods jitcore implements (docs/80), for the
// architectures it has no machine code for and for the tests that check its machine code against them
// (coreoracle).

func mapPrototypeSetGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagMapTable, "Map.prototype.set")
	if err != nil {
		return value.Undefined, err
	}
	return this, vm.htInsert(objRef, normalizeKey(arg(args, 0)), arg(args, 1))
}

func mapPrototypeGetGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	zzBuiltinEntered("Map.prototype.get") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	_, table, err := vm.tableOf(this, value.TagMapTable, "Map.prototype.get")
	if err != nil {
		return value.Undefined, err
	}
	g := vm.geometry(table)
	if i := vm.htFind(g, normalizeKey(arg(args, 0))); i != value.HTEmpty {
		return vm.htValue(g.Ref, g.DataBase, g.Stride, i), nil
	}
	return value.Undefined, nil
}

func mapPrototypeHasGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	zzBuiltinEntered("Map.prototype.has") // fold-row instrument (internal/js/runtime/builtinfold.go); nil in production
	return vm.collectionHas(this, value.TagMapTable, "Map.prototype.has", arg(args, 0))
}

func mapPrototypeDeleteGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagMapTable, "Map.prototype.delete")
	if err != nil {
		return value.Undefined, err
	}
	return boolVal(vm.htDelete(table, normalizeKey(arg(args, 0)))), nil
}

func mapPrototypeClearGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagMapTable, "Map.prototype.clear")
	if err != nil {
		return value.Undefined, err
	}
	vm.htClear(table)
	return value.Undefined, nil
}

func setPrototypeAddGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.add")
	if err != nil {
		return value.Undefined, err
	}
	return this, vm.htInsert(objRef, normalizeKey(arg(args, 0)), value.Undefined)
}

func setPrototypeHasGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.collectionHas(this, value.TagSetTable, "Set.prototype.has", arg(args, 0))
}

func setPrototypeDeleteGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.delete")
	if err != nil {
		return value.Undefined, err
	}
	return boolVal(vm.htDelete(table, normalizeKey(arg(args, 0)))), nil
}

func setPrototypeClearGo(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagSetTable, "Set.prototype.clear")
	if err != nil {
		return value.Undefined, err
	}
	vm.htClear(table)
	return value.Undefined, nil
}

func (vm *VM) collectionHas(this value.Value, tag uint8, method string, key value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, tag, method)
	if err != nil {
		return value.Undefined, err
	}
	g := vm.geometry(table)
	return boolVal(vm.htFind(g, normalizeKey(key)) != value.HTEmpty), nil
}

func weakMapPrototypeSetGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagWeakMapTable, "WeakMap.prototype.set")
	if err != nil {
		return value.Undefined, err
	}
	key := arg(args, 0)
	if !vm.canBeHeldWeakly(key) {
		return value.Undefined, vm.throwType("Invalid value used as weak map key")
	}
	return this, vm.htInsert(objRef, key, arg(args, 1))
}

func weakMapPrototypeGetGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagWeakMapTable, "WeakMap.prototype.get")
	if err != nil {
		return value.Undefined, err
	}
	key := arg(args, 0)
	if !vm.canBeHeldWeakly(key) {
		return value.Undefined, nil
	}
	g := vm.geometry(table)
	if i := vm.htFind(g, key); i != value.HTEmpty {
		return vm.htValue(g.Ref, g.DataBase, g.Stride, i), nil
	}
	return value.Undefined, nil
}

func weakMapPrototypeHasGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagWeakMapTable, "WeakMap.prototype.has")
	if err != nil {
		return value.Undefined, err
	}
	key := arg(args, 0)
	if !vm.canBeHeldWeakly(key) {
		return value.False, nil
	}
	g := vm.geometry(table)
	return boolVal(vm.htFind(g, key) != value.HTEmpty), nil
}

func weakMapPrototypeDeleteGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagWeakMapTable, "WeakMap.prototype.delete")
	if err != nil {
		return value.Undefined, err
	}
	key := arg(args, 0)
	if !vm.canBeHeldWeakly(key) {
		return value.False, nil
	}
	return boolVal(vm.htDelete(table, key)), nil
}

func weakSetPrototypeAddGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, _, err := vm.tableOf(this, value.TagWeakSetTable, "WeakSet.prototype.add")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !vm.canBeHeldWeakly(v) {
		return value.Undefined, vm.throwType("Invalid value used in weak set")
	}
	return this, vm.htInsert(objRef, v, value.Undefined)
}

func weakSetPrototypeHasGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagWeakSetTable, "WeakSet.prototype.has")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !vm.canBeHeldWeakly(v) {
		return value.False, nil
	}
	g := vm.geometry(table)
	return boolVal(vm.htFind(g, v) != value.HTEmpty), nil
}

func weakSetPrototypeDeleteGo(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	_, table, err := vm.tableOf(this, value.TagWeakSetTable, "WeakSet.prototype.delete")
	if err != nil {
		return value.Undefined, err
	}
	v := arg(args, 0)
	if !vm.canBeHeldWeakly(v) {
		return value.False, nil
	}
	return boolVal(vm.htDelete(table, v)), nil
}
