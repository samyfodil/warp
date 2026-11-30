package runtime

// Class private members (`#x`). A private field is stored as an ordinary entry in the object's
// entry chain, flagged value.PropPrivate and keyed by an unforgeable, compile-time-mangled name
// (one per declaring class — see the compiler's private scope). Because the key is distinct from
// every public property name and private entries are non-enumerable, public operations never reach
// it: reads/writes by a public key can't match the private key, enumeration is enumerable-filtered,
// and Object.getOwnPropertyNames skips PropPrivate explicitly. Accessing a private field on an
// object that lacks it (not constructed by the declaring class) is a TypeError — the brand check
// the spec gives [[Get]]/[[Set]] on a PrivateName.
//
// This slice covers private FIELDS + the `#x in obj` brand check; private methods/accessors (which,
// without closures, need their shared function installed per-instance at construction) are deferred.

import (
	"strings"

	"github.com/samyfodil/warp/internal/value"
)

// privateName decodes a private key's content, "\x00#id\x00name\x00kind\x00class" (the compiler's
// pushPrivScope): the member's #name, its kind (f a field, m an instance method or accessor, s a
// static one) and its class's own name.
func (vm *VM) privateName(keyRef uint32) (name string, kind byte, class string) {
	parts := strings.Split(vm.strContentBE(keyRef), "\x00")
	if len(parts) < 3 {
		return "#", 'f', "anonymous"
	}
	name = "#" + parts[2]
	kind, class = 'f', "anonymous"
	if len(parts) >= 5 && len(parts[3]) == 1 {
		kind, class = parts[3][0], parts[4]
	}
	return name, kind, class
}

// privateMiss is V8's TypeError for reading (or, with write, writing) private member keyRef of obj,
// which does not carry it: a null or undefined obj is a failed property access; a method's brand
// check names the class.
func (vm *VM) privateMiss(obj value.Value, keyRef uint32, write bool) error {
	name, kind, class := vm.privateName(keyRef)
	switch {
	case obj == value.Null || obj == value.Undefined:
		return vm.nullishNameError(obj, name, write)
	case kind == 'm':
		return vm.typeErr("Receiver must be an instance of class " + class)
	case kind == 's':
		return vm.typeErr("Receiver must be class " + class)
	case write:
		return vm.typeErr("Cannot write private member " + name + " to an object whose class did not declare it")
	}
	return vm.typeErr("Cannot read private member " + name + " from an object whose class did not declare it")
}

// privateInError is the TypeError of `#x in obj` for a non-object obj.
func (vm *VM) privateInError(obj value.Value, keyRef uint32) error {
	name, _, _ := vm.privateName(keyRef)
	return vm.throwType("Cannot use 'in' operator to search for '" + name + "' in " + vm.NoSideEffectsToString(obj))
}

// svcPrivateKeyRef extracts the private-key string ref from a lowered service operand — the
// service-tier mirror of regKeyRef. The key register is compiler-synthesized (the boxed
// OpFreshPrivateKey local), so a non-string here means a corrupt program, the same class of
// failure regKeyRef surfaces as badNameIndex on the bytecode tier.
func svcPrivateKeyRef(payload, kind uint64) (uint32, error) {
	if k := (value.Value{Kind: kind, Payload: payload}); k.IsString() {
		return k.Ref(), nil
	}
	return 0, badNameIndex(0)
}

// privateEntry finds an OWN private DATA entry (PropPrivate) keyed by keyRef, returning its value-
// box ref and whether found. Private data elements stay BOXED under the inline-value layout
// (addPrivate allocates the box): the VM's internal slots (iterator state, boxed intl data) hold
// the returned box ref across arbitrary user code, and a box ref — unlike an entry (cell, offset)
// locator — survives deleteProp's entry compaction. A public lookup can never reach here
// (different op), but the PropPrivate guard keeps the two element kinds cleanly split.
func (vm *VM) privateEntry(objRef, keyRef uint32) (boxRef uint32, found bool) {
	cellRef, eOff, ok := vm.privateEntryLoc(objRef, keyRef)
	if !ok {
		return 0, false
	}
	if raw := vm.entryRaw(cellRef, eOff); raw.IsBox() {
		return raw.Ref(), true
	}
	return 0, false
}

// privateEntryLoc is where privateEntry finds keyRef's entry.
func (vm *VM) privateEntryLoc(objRef, keyRef uint32) (cellRef uint32, eOff int, found bool) {
	cellRef, eOff, flags, ok := vm.heap.OwnEntry(objRef, keyRef, 0)
	if !ok {
		return 0, 0, false
	}
	if flags&value.PropPrivate == 0 {
		// An ordinary property under the same name ref comes first: walk for the private entry.
		ok = false
		vm.forEachEntry(objRef, func(c uint32, o int, nameRef uint32) bool {
			if nameRef == keyRef && vm.readU32(c, o+value.PropFlagsOff)&value.PropPrivate != 0 {
				cellRef, eOff, ok = c, o, true
				return false
			}
			return true
		})
	}
	return cellRef, eOff, ok
}

// privateEntryAt is privateEntry through at, the indexes in an entry chain keyRef was found at last:
// objects one constructor gave their private entries in one order hold keyRef at one index, which a
// name compare confirms, as an inline cache's map check confirms a field offset. Two ways keep a key
// two kinds of object share; a miss looks keyRef up and makes its index the first way.
func (vm *VM) privateEntryAt(objRef, keyRef uint32, at *[2]uint32) (boxRef uint32, found bool) {
	count := vm.readU32(objRef, value.ObjCountOff)
	for w := range at {
		if at[w] >= count {
			continue
		}
		c, o := vm.heap.EntryAt(objRef, at[w])
		if vm.readU32(c, o+value.PropNameOff) == keyRef &&
			vm.readU32(c, o+value.PropFlagsOff)&(value.PropPrivate|value.PropDeleted) == value.PropPrivate {
			if raw := vm.entryRaw(c, o); raw.IsBox() {
				return raw.Ref(), true
			}
		}
	}
	cellRef, eOff, ok := vm.privateEntryLoc(objRef, keyRef)
	if !ok {
		return 0, false
	}
	at[0], at[1] = vm.heap.EntryIndex(objRef, cellRef, eOff), at[0]
	if raw := vm.entryRaw(cellRef, eOff); raw.IsBox() {
		return raw.Ref(), true
	}
	return 0, false
}

// isOwnProperty reports whether an entry's flags describe an ordinary own PROPERTY — something
// [[OwnPropertyKeys]] yields. A PropPrivate entry (a class `#x`, or one of the VM's own internal
// slots) is not: it has no property key at all, so every operation the spec defines over own keys
// must step over it. That is not cosmetic for the integrity levels in particular:
//
//   - SetIntegrityLevel (Object.freeze) must not clear a private element's [[Writable]] — `o.#x = v`
//     on a frozen object is required to keep working;
//   - TestIntegrityLevel (Object.isFrozen/isSealed) must not read one either, or an object frozen
//     BEFORE a subclass stamped its private field on it reports isFrozen === false.
func isOwnProperty(flags uint32) bool { return flags&value.PropPrivate == 0 }

// privateAddGuard is the shared prefix of PrivateFieldAdd (7.3.28) and PrivateMethodOrAccessorAdd
// (7.3.29) — the two operations that give a JS object a NEW private element. Both begin the same way:
//
//  1. If the host is a web browser, perform HostEnsureCanAddPrivateElement(O). We are not a browser,
//     so this is the default "return unused" — nothing to do.
//  2. Let entry be PrivateElementFind(O, P); if entry is not empty, throw a TypeError exception.
//
// In ECMA-262 there is NO [[Extensible]] check: a private element is not a property, so
// Object.freeze/seal/preventExtensions do not stop it being stamped on — the idiomatic shape being a
// base constructor that freezes `this` (or returns a frozen object) before a subclass's field
// initializers run, matching node and bun.
//
// The TC39 stage-3 proposal "Non-extensible Applies to Private" would add that check (SpiderMonkey
// ships it; V8 and JSC do not). It is deliberately not implemented: it would put warp ahead of V8 and
// JSC on a change flagged as a web-compatibility risk. Three test262 files cover it:
// language/statements/class/{elements/private-class-field-on-nonextensible-objects,
// subclass/private-class-field-on-nonextensible-return-override}.js and
// language/import/import-defer/evaluation-triggers/ignore-private-name-access.js. Adopting it is one
// `if !vm.isExtensible(objRef) { throwType }` here plus inverting the affected rows of
// private_nonextensible_test.go and class_scoping_test.go.
//
// The guard deliberately lives here and NOT in addPrivate: the VM's own internal slots (iterator
// state, WeakRef targets, boxed Intl data) go through addPrivate and are not JS private elements at
// all, so the duplicate-key TypeError must not reach them.
// privateTwiceError is the TypeError of giving an object a private element it already has: a field
// by name, methods and accessors as their class's.
func (vm *VM) privateTwiceError(keyRef uint32) error {
	name, kind, class := vm.privateName(keyRef)
	if kind == 'f' {
		return vm.throwType("Cannot initialize " + name + " twice on the same object")
	}
	return vm.throwType("Cannot initialize private methods of class " + class + " twice on the same object")
}

func (vm *VM) privateAddGuard(objRef, keyRef uint32) error {
	if _, dup := vm.privateEntry(objRef, keyRef); dup {
		return vm.privateTwiceError(keyRef)
	}
	return nil
}

// addPrivate installs a fresh own private element keyRef=v on objRef (the construction-time
// [[PrivateFieldAdd]], and the class-definition install of a private method onto the prototype).
// Private elements are writable but never enumerable/configurable — and always BOXED (see
// privateEntry): the value is wrapped in a box cell so a held box ref stays valid.
func (vm *VM) addPrivate(objRef, keyRef uint32, v value.Value) error {
	box, err := vm.allocBox(v)
	if err != nil {
		return err
	}
	return vm.addPrivateBox(objRef, keyRef, box)
}

// addPrivateBox is addPrivate with the element's box given: one box several elements share when
// nothing ever writes them (the non-constructor marker, notCtorBox).
func (vm *VM) addPrivateBox(objRef, keyRef, box uint32) error {
	count, extensible := vm.objCountAndExtensible(objRef)
	_ = extensible // private installs bypass [[Extensible]] (spec: private elements are not properties)
	cellRef, eOff, err := vm.appendSlot(objRef, count)
	if err != nil {
		return err
	}
	vm.writeU32(cellRef, eOff+value.PropNameOff, keyRef)
	vm.writeCellValue(cellRef, eOff+value.PropValueOff, value.NewBox(box))
	vm.writeU32(cellRef, eOff+value.PropFlagsOff, value.PropPrivate|value.PropWritable)
	vm.writeU32(objRef, value.ObjCountOff, count+1)
	if err := vm.objHashAfterAppend(objRef, keyRef, cellRef, eOff, count+1); err != nil {
		return err
	}
	return nil
}

// privateMethod resolves a private METHOD/accessor keyRef on obj as an OWN private element, returning
// its entry locator and whether found. Private
// methods/accessors are installed per-instance during InitializeInstanceElements (instance members,
// via the field-init closure) or once on the constructor (static members) — never on the prototype —
// so the own-entry lookup IS the spec's PrivateBrandCheck: an instance reaches the method only once
// its declaring class's InitializeInstanceElements has run (after super returns), and a subclass
// receiver of a static private method (which carries no own brand) correctly does not.
func (vm *VM) privateMethod(objRef, keyRef uint32) (entryCell uint32, entryOff int, flags uint32, found bool) {
	if eCell, eOff, fl, ok := vm.ownEntryAny(objRef, keyRef); ok && fl&value.PropPrivate != 0 { // ownEntry hides private entries
		return eCell, eOff, fl, true
	}
	return 0, 0, 0, false
}

// getPrivateMethod reads private member keyRef off obj — a data method's function, or a private
// getter's result (invoked with this = obj). A TypeError when obj carries no such private member.
func (vm *VM) getPrivateMethod(obj value.Value, keyRef uint32) (value.Value, error) {
	if obj.IsObjectLike() {
		if eCell, eOff, flags, found := vm.privateMethod(obj.Ref(), keyRef); found {
			if flags&value.PropAccessor != 0 {
				getter := vm.accessorGetter(vm.entryPayload(eCell, eOff))
				if !getter.IsFunction() { // PrivateFieldGet step 6b: an accessor with no [[Get]] throws
					name, _, _ := vm.privateName(keyRef)
					return value.Undefined, vm.throwType("'" + name + "' was defined without a getter")
				}
				return vm.Call(getter, obj, nil)
			}
			return vm.entryValue(eCell, eOff), nil
		}
	}
	return value.Undefined, vm.privateMiss(obj, keyRef, false)
}

// setPrivateMethod assigns through a private setter (`this.#x = v` where #x is a private accessor).
// Assigning a private data method is a TypeError; a missing private member is the brand TypeError.
func (vm *VM) setPrivateMethod(obj value.Value, keyRef uint32, v value.Value) error {
	if obj.IsObjectLike() {
		if eCell, eOff, flags, found := vm.privateMethod(obj.Ref(), keyRef); found {
			if flags&value.PropAccessor != 0 {
				set, err := vm.invokeSetterResult(vm.entryPayload(eCell, eOff), obj, v)
				if err != nil {
					return err
				}
				if !set { // a getter-only private accessor: a write is always a TypeError (no [[Set]])
					name, _, _ := vm.privateName(keyRef)
					return vm.throwType("'" + name + "' was defined without a setter")
				}
				return nil
			}
			name, _, _ := vm.privateName(keyRef)
			return vm.throwType("Private method '" + name + "' is not writable")
		}
	}
	return vm.privateMiss(obj, keyRef, true)
}

// hasPrivateMethod is `#m in obj` for a private method/accessor (no throw).
func (vm *VM) hasPrivateMethod(obj value.Value, keyRef uint32) bool {
	if !obj.IsObjectLike() {
		return false
	}
	_, _, _, found := vm.privateMethod(obj.Ref(), keyRef)
	return found
}

// markPrivate flips an own property to a private element: set PropPrivate, clear PropEnumerable. It
// finalizes a private accessor installed via the ordinary OpDefineGetter/Setter ops.
//
// Currently unreachable: its only dispatch site is bytecode.OpMarkPrivate, which no compiler emits
// Private accessors are
// installed by definePrivateAccessorHalf, which flags the entry itself. Kept because the opcode is
// still defined and the append-only opcode table cannot drop it; delete both together or not at all.
func (vm *VM) markPrivate(objRef, keyRef uint32) {
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if nameRef == keyRef {
			flags := vm.readU32(cellRef, eOff+value.PropFlagsOff)
			if flags&value.PropAccessor == 0 { // uphold the boxed-private invariant (see privateEntry)
				if raw := vm.entryRaw(cellRef, eOff); !raw.IsBox() {
					if box, err := vm.allocBox(raw); err == nil {
						vm.writeCellValue(cellRef, eOff+value.PropValueOff, value.NewBox(box))
					}
				}
			}
			vm.writeU32(cellRef, eOff+value.PropFlagsOff, (flags|value.PropPrivate)&^value.PropEnumerable)
			vm.heap.ShapeReattr(objRef, cellRef, eOff)
			return false
		}
		return true
	})
}

// definePrivateAccessorHalf installs the getter (isGetter) or setter half of a STATIC private
// accessor (`class C { static get #x(){} static set #x(v){} }`) on objRef, preserving the other half
// when the element is already there. It is defineAccessorHalf's private twin and exists because the
// two must not share a lookup: defineAccessorHalf resolves the key through ownEntry, which steps
// over private entries, so it could neither find the getter half THIS function flagged private when it
// installed it (the setter would silently drop it) nor be allowed to find it — an ordinary
// Object.defineProperty must never repurpose an internal slot into an accessor. Hence ownEntryAny
// here, and only here plus privateMethod.
//
// Private elements are never enumerable and never [[Configurable]]-checked: a private accessor is not
// a property, so DefinePropertyOrThrow's redefinition rules do not apply to the second half.
func (vm *VM) definePrivateAccessorHalf(objRef, keyRef uint32, fn value.Value, isGetter bool) error {
	getter, setter := value.Undefined, value.Undefined
	eCell, eOff, fl, found := vm.ownEntryAny(objRef, keyRef)
	if found && fl&value.PropAccessor != 0 {
		acc := vm.entryPayload(eCell, eOff)
		getter, setter = vm.accessorGetter(acc), vm.accessorSetter(acc)
	}
	if isGetter {
		getter = fn
	} else {
		setter = fn
	}
	cell, err := vm.makeAccessor(getter, setter)
	if err != nil {
		return err
	}
	flags := uint32(value.PropAccessor | value.PropPrivate)
	if found {
		vm.writeCellValue(eCell, eOff+value.PropValueOff, value.Value{Kind: 0, Payload: uint64(cell)})
		vm.writeU32(eCell, eOff+value.PropFlagsOff, flags)
		vm.heap.ShapeReattr(objRef, eCell, eOff)
		return nil
	}
	count := vm.readU32(objRef, value.ObjCountOff)
	cellRef, off, err := vm.appendSlot(objRef, count)
	if err != nil {
		return err
	}
	vm.writeU32(cellRef, off+value.PropNameOff, keyRef)
	vm.writeCellValue(cellRef, off+value.PropValueOff, value.Value{Kind: 0, Payload: uint64(cell)})
	vm.writeU32(cellRef, off+value.PropFlagsOff, flags)
	vm.writeU32(objRef, value.ObjCountOff, count+1)
	return vm.objHashAfterAppend(objRef, keyRef, cellRef, off, count+1)
}

// getPrivate reads private keyRef off obj, throwing a TypeError when obj is not an object or lacks
// the element (the brand check).
func (vm *VM) getPrivate(obj value.Value, keyRef uint32) (value.Value, error) {
	if obj.IsObjectLike() {
		if box, found := vm.privateEntry(obj.Ref(), keyRef); found {
			return vm.readBox(box), nil
		}
	}
	return value.Undefined, vm.privateMiss(obj, keyRef, false)
}

// setPrivate writes v to private keyRef on obj, throwing a TypeError when obj lacks the element.
func (vm *VM) setPrivate(obj value.Value, keyRef uint32, v value.Value) error {
	if obj.IsObjectLike() {
		if box, found := vm.privateEntry(obj.Ref(), keyRef); found {
			vm.writeBox(box, v)
			return nil
		}
	}
	return vm.privateMiss(obj, keyRef, true)
}

// hasPrivate is `#x in obj`: whether obj carries the private element keyRef (no throw).
func (vm *VM) hasPrivate(obj value.Value, keyRef uint32) bool {
	if !obj.IsObjectLike() {
		return false
	}
	_, found := vm.privateEntry(obj.Ref(), keyRef)
	return found
}
