package runtime

// Module Namespace exotic object — the value `import()` resolves to. It is an ordinary object cell
// marked with the ObjModuleNamespace flag (no internal cell: its export bindings live as normal own
// entries). Most of its exotic behaviour falls out of how it is built: a null prototype makes a
// missing-key [[Get]]/[[HasProperty]] return undefined/false; non-configurable export entries make
// [[Delete]] fail; the stored attribute flags make [[GetOwnProperty]] report {writable, enumerable,
// !configurable}; the non-extensible flag makes [[IsExtensible]] false and [[PreventExtensions]] a
// no-op success. Only two behaviours need an explicit hook (see setPropResult / defineOwnProp): the
// spec's [[Set]] and [[DefineOwnProperty]] always fail even though exports report writable:true.

import (
	"slices"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/value"
)

// isNamespace reports whether objRef is a Module Namespace exotic object.
func (vm *VM) isNamespace(objRef uint32) bool {
	return vm.readU32(objRef, value.ObjFlagsOff)&value.ObjModuleNamespace != 0
}

// opFinishNamespace converts the plain object built by <main>'s namespace trailer into a Module
// Namespace exotic: collect its export entries (set by the trailer in any order — local exports,
// re-exports, and runtime `export *` copies), rebuild them SORTED by name and non-configurable, append
// a non-enumerable Symbol.toStringTag "Module" last, drop the prototype to null, and mark it
// non-extensible + module-namespace. Sorting at runtime (not relying on compiler order) is what lets a
// runtime-resolved `export *` name take its place in [[OwnPropertyKeys]] order.
func (vm *VM) opFinishNamespace(objRef uint32) error {
	type exp struct {
		key uint32
		v   value.Value
	}
	var exports []exp
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		exports = append(exports, exp{nameRef, vm.entryValue(cellRef, eOff)}) // all are string keys here
		return true
	})
	// SortStringListByCodeUnit (6.1.4.2): code-unit order, not Go's byte compare (code-POINT order).
	var serr error
	slices.SortStableFunc(exports, func(a, b exp) int {
		c, err := arenastr.Compare(vm.mem, a.key, b.key)
		if err != nil {
			serr = err
		}
		return c
	})
	if serr != nil {
		return serr
	}

	// Clear the object's entries and re-append the exports in sorted order (writable + enumerable, NOT
	// configurable), each under its interned key, for a clean, ordered entry chain.
	// Rebuild on a BOXED-props object: importAlias needs each entry's box ref, so flag before
	// re-appending (appendProp then boxes every entry).
	vm.writeU32(objRef, value.ObjFlagsOff, vm.readU32(objRef, value.ObjFlagsOff)|value.ObjBoxedProps)
	vm.shapeDemote(objRef)
	vm.writeU32(objRef, value.ObjCountOff, 0)
	vm.heap.ForgetNames(objRef)
	vm.shapeDemote(objRef)
	// Drop any property index with the entries: ownEntry treats a present index as authoritative,
	// and the re-append below would double-insert every name into the stale one (≥32 exports).
	vm.heap.SetHashRef(objRef, 0)
	for _, e := range exports {
		if err := vm.appendProp(objRef, e.key, e.v, value.PropWritable|value.PropEnumerable); err != nil {
			return err
		}
	}
	// Symbol.toStringTag = "Module" {writable:false, enumerable:false, configurable:false}, last.
	if vm.symToStringTag != 0 {
		tag, err := vm.AllocString("Module")
		if err != nil {
			return err
		}
		if err := vm.appendProp(objRef, vm.symToStringTag, tag, 0); err != nil {
			return err
		}
	}
	vm.writeU32(objRef, value.ObjProtoOff, 0) // [[GetPrototypeOf]] is null
	vm.shapeDemote(objRef)
	flags := vm.readU32(objRef, value.ObjFlagsOff)
	vm.writeU32(objRef, value.ObjFlagsOff, flags|value.ObjModuleNamespace|value.ObjNonExtensible)
	vm.shapeDemote(objRef)
	return nil
}

// nsOwnPropertyGuard is the Module Namespace exotic's [[GetOwnProperty]] preamble, run by every
// operation that reports on an own export — getOwnPropertyDescriptor, hasOwnProperty,
// propertyIsEnumerable, Object.keys, for-in. It carries the exotic's two non-ordinary steps:
//
//   - GetModuleExportsList: on a DEFERRED namespace, a non-symbol-like key must evaluate the module
//     before there is any export list to report on.
//   - "[[GetOwnProperty]] is defined in terms of [[Get]]": step 4 is `? O.[[Get]](P, O)`, so the
//     operation inherits [[Get]]'s ReferenceError when the export's binding is still in its TDZ. The
//     entry exists as an own key from link time; only its value is absent (the aliased module box
//     holds the Missing sentinel).
//
// Free for every other object: the namespace flag is tested first.
func (vm *VM) nsOwnPropertyGuard(objRef, keyRef uint32) error {
	if err := vm.deferredTouch(objRef, keyRef); err != nil {
		return err
	}
	if !vm.isNamespace(objRef) {
		return nil
	}
	v, flags, found := vm.getOwnProp(objRef, keyRef)
	if found && flags&value.PropAccessor == 0 && v.IsMissing() {
		return vm.throwRef("Cannot access '" + vm.mem.ReadString(keyRef) + "' before initialization")
	}
	return nil
}

// nsTestIntegrity is TestIntegrityLevel (7.3.16) of namespace objRef, which is not extensible: the
// [[GetOwnProperty]] of each key in order, which throws for an export still uninitialized. Exports
// are not configurable, so the namespace is sealed once none throws; an export is writable, so it is
// frozen only with no export, and the first initialized one answers false before any later one is
// read. A deferred namespace evaluates first, as its [[OwnPropertyKeys]] does.
func (vm *VM) nsTestIntegrity(objRef uint32, frozen bool) (bool, error) {
	if err := vm.deferredTouch(objRef, 0); err != nil {
		return false, err
	}
	ok := true
	var err error
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		f := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if f&value.PropAccessor != 0 || !isOwnProperty(f) || vm.isSymbolKey(nameRef) {
			return true
		}
		if vm.entryValue(cellRef, eOff).IsMissing() {
			err = vm.throwRef("Cannot access '" + vm.mem.ReadString(nameRef) + "' before initialization")
			return false
		}
		if frozen {
			ok = false
			return false
		}
		return true
	})
	return ok && err == nil, err
}

// nsUninitCheckAll is nsOwnPropertyGuard over every own export — for the operations that report on
// the whole namespace at once (Object.keys, for-in enumeration), each of which consults
// [[GetOwnProperty]] per key and so throws if ANY export is still uninitialized. A deferred namespace
// evaluates first (there is no key to be symbol-like about: the operation names them all).
func (vm *VM) nsUninitCheckAll(objRef uint32) error {
	if err := vm.deferredTouch(objRef, 0); err != nil {
		return err
	}
	if !vm.isNamespace(objRef) {
		return nil
	}
	var err error
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropAccessor != 0 {
			return true
		}
		if vm.entryValue(cellRef, eOff).IsMissing() {
			err = vm.throwRef("Cannot access '" + vm.mem.ReadString(nameRef) + "' before initialization")
			return false
		}
		return true
	})
	return err
}
