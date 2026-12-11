package runtime

// WeakMap and WeakSet. Both reuse the Map/Set deterministic hash table verbatim (see mapset.go) — a
// WeakMap is a Map table (key+value, 32B stride) and a WeakSet is a Set table (key-only, 16B stride),
// distinguished only by a dedicated internal-cell tag (TagWeakMapTable/TagWeakSetTable) so the brand
// check separates them from Map/Set. The differences from Map/Set: keys must be weakly holdable
// (objects, or non-registered symbols), there is no size, iteration, forEach, or clear, and get/has/
// delete with an unholdable key answer falsy instead of throwing.
//
// The keys are held weakly, and a WeakMap value only while its key is live (an ephemeron, as V8's
// EphemeronHashTable): the collector marks a value once the mark reaches its key and tombstones the
// entries whose key died (heap.Tracer.MarkEphemerons, ClearDeadWeak). A full table drops its
// tombstones rather than doubling over them (htRebuildWeak).

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// canBeHeldWeakly is the spec's CanBeHeldWeakly: an object, or a non-registered Symbol (a Symbol.for
// symbol lives in the global registry forever, so it cannot be held weakly).
func (vm *VM) canBeHeldWeakly(v value.Value) bool {
	if v.IsObjectLike() {
		return true
	}
	return v.IsSymbol() && !vm.symbolIsRegistered(v)
}

// symbolIsRegistered reports whether sym is in the global Symbol.for registry.
func (vm *VM) symbolIsRegistered(sym value.Value) bool {
	return vm.mem.Cell(mem.Ref(sym.Ref())).Aux&value.SymRegisteredAux != 0
}

// ── WeakMap ─────────────────────────────────────────────────────────────────────

func hostWeakMapCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("WeakMap"); err != nil { // 24.3.1.1 step 1
		return value.Undefined, err
	}
	table, err := vm.newHashTable(value.TagWeakMapTable, htInitCap, htInitCap, mapStride)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(this.Ref(), table)
	return value.Undefined, vm.collectionFill(this, arg(args, 0), true) // fills via this.set (validates keys)
}

// hostWeakMapGetOrInsert is WeakMap.prototype.getOrInsert(key, value) (upsert proposal).
func hostWeakMapGetOrInsert(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, table, err := vm.tableOf(this, value.TagWeakMapTable, "WeakMap.prototype.getOrInsert")
	if err != nil {
		return value.Undefined, err
	}
	key := arg(args, 0)
	if !vm.canBeHeldWeakly(key) {
		return value.Undefined, vm.throwType("Invalid value used as weak map key")
	}
	g := vm.geometry(table)
	if i := vm.htFind(g, key); i != value.HTEmpty {
		return vm.htValue(g.Ref, g.DataBase, g.Stride, i), nil
	}
	val := arg(args, 1)
	return val, vm.htInsert(objRef, key, val)
}

// hostWeakMapGetOrInsertComputed is WeakMap.prototype.getOrInsertComputed(key, callbackfn). Per spec the
// CanBeHeldWeakly check precedes the IsCallable check.
func hostWeakMapGetOrInsertComputed(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	objRef, table, err := vm.tableOf(this, value.TagWeakMapTable, "WeakMap.prototype.getOrInsertComputed")
	if err != nil {
		return value.Undefined, err
	}
	key := arg(args, 0)
	if !vm.canBeHeldWeakly(key) {
		return value.Undefined, vm.throwType("Invalid value used as weak map key")
	}
	cb := arg(args, 1)
	if !cb.IsFunction() {
		return value.Undefined, vm.throwType("WeakMap.prototype.getOrInsertComputed callbackfn is not a function")
	}
	g := vm.geometry(table)
	if i := vm.htFind(g, key); i != value.HTEmpty {
		return vm.htValue(g.Ref, g.DataBase, g.Stride, i), nil
	}
	val, err := vm.call1(cb, value.Undefined, key)
	if err != nil {
		return value.Undefined, err
	}
	return val, vm.htInsert(objRef, key, val)
}

// ── WeakSet ─────────────────────────────────────────────────────────────────────

func hostWeakSetCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("WeakSet"); err != nil { // 24.4.1.1 step 1
		return value.Undefined, err
	}
	table, err := vm.newHashTable(value.TagWeakSetTable, htInitCap, htInitCap, setStride)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(this.Ref(), table)
	return value.Undefined, vm.collectionFill(this, arg(args, 0), false) // fills via this.add (validates)
}

// ── install ─────────────────────────────────────────────────────────────────────

// installWeakMapSet sets up WeakMap and WeakSet; it needs installSymbol (@@toStringTag) and installMapSet (shared hash-table helpers, collectionFill) first.
func (vm *VM) installWeakMapSet() error {
	wmProto, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(wmProto, map[string]HostFunc{
		"get": weakMapPrototypeGetFn, "set": weakMapPrototypeSetFn, "has": weakMapPrototypeHasFn, "delete": weakMapPrototypeDeleteFn,
		"getOrInsert": weakMapPrototypeGetOrInsertFn, "getOrInsertComputed": hostWeakMapGetOrInsertComputed,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(wmProto.Ref(), map[string]int{
		"get": 1, "set": 2, "has": 1, "delete": 1, "getOrInsert": 2, "getOrInsertComputed": 2,
	}); err != nil {
		return err
	}
	if err := vm.setToStringTag(wmProto.Ref(), "WeakMap"); err != nil {
		return err
	}
	wmCtor, err := vm.installCtor("WeakMap", wmProto, hostWeakMapCtor, nil)
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(wmCtor.Ref(), 0); err != nil {
		return err
	}

	wsProto, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(wsProto, map[string]HostFunc{
		"add": weakSetPrototypeAddFn, "has": weakSetPrototypeHasFn, "delete": weakSetPrototypeDeleteFn,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(wsProto.Ref(), map[string]int{"add": 1, "has": 1, "delete": 1}); err != nil {
		return err
	}
	if err := vm.setToStringTag(wsProto.Ref(), "WeakSet"); err != nil {
		return err
	}
	wsCtor, err := vm.installCtor("WeakSet", wsProto, hostWeakSetCtor, nil)
	if err != nil {
		return err
	}
	return vm.setFuncLength(wsCtor.Ref(), 0)
}
