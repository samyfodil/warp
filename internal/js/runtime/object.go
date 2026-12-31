package runtime

// Object property storage. An object value is a mem ref to an object cell laid out as in
// value's "object heap layout": a fixed run of DirectProps inline (nameRef, valueRef)
// entries, then a chain of constant-size extension cells linked by a trailing nextRef
// (an ext2-inode-style direct + indirect scheme). A property name is an interned heap
// string (one per distinct name, so a name compare is u32 ref-equality); a property value
// lives in its own value-box cell holding one tagged Value. Growth links a fresh extension
// — it never copies — so an object's ref is stable for the object's whole life.
//
// Everything is in mem: object cell, extension cells, value boxes, name strings, the resolved
// constant pool (TagConsts), and the property-name intern table (TagInternTable) — no JS runtime
// state on the Go heap. The layout constants and offsets are value's, read here and (later) by the
// native codegen, so the two cannot drift.

import (
	"fmt"
	"github.com/samyfodil/warp/internal/heap"
	"math"
	"sort"
	"strconv"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// badNameIndex reports a property/global name operand that indexes past the Strings pool:
// malformed bytecode (a crafted .warp), surfaced as ErrUnknownOpcode rather than guessed.
func badNameIndex(idx uint16) error {
	return fmt.Errorf("%w: name string index %d out of range", ErrUnknownOpcode, idx)
}

// badOperand reports an op whose register holds a value of a kind no compiler gives it there:
// malformed bytecode, surfaced as ErrUnknownOpcode as badNameIndex is.
func badOperand(op bytecode.Op, what string) error {
	return fmt.Errorf("%w: %v %s", ErrUnknownOpcode, op, what)
}

// readU32 / writeU32 access a little-endian u32 field at bodyOff within the cell at ref.
// They re-fetch Body each call, so they stay valid across an Alloc that grows the backing
// (the forbidden move is caching a Body slice across an alloc, which these never do).
func (vm *VM) readU32(ref uint32, bodyOff int) uint32 {
	return vm.mem.ReadU32(mem.Ref(ref), bodyOff)
}

func (vm *VM) writeU32(ref uint32, bodyOff int, v uint32) {
	vm.mem.Barrier(mem.Ref(ref)) // a structural write (link/name/proto/…) into a tenured cell must re-trace it
	vm.mem.WriteU32(mem.Ref(ref), bodyOff, v)
}

// readBox / writeBox read and write the tagged Value in a value-box cell (heap.Heap).
func (vm *VM) readBox(boxRef uint32) value.Value { return vm.heap.ReadBox(boxRef) }

func (vm *VM) writeBox(boxRef uint32, v value.Value) { vm.heap.WriteBox(boxRef, v) }

// isExtensible reports whether new own properties may be added to the object at objRef — true unless
// Object.preventExtensions/seal/freeze has cleared its [[Extensible]] (set the ObjNonExtensible flag).
func (vm *VM) isExtensible(objRef uint32) bool {
	return vm.readU32(objRef, value.ObjFlagsOff)&value.ObjNonExtensible == 0
}

// preventExtensions clears the object's [[Extensible]] so no further own property can be added.
// Existing properties are untouched; idempotent (a no-op once the bit is set). A function's deferred
// own properties (materializeFuncTail) are made first: they are its own already, and once the bit is
// set they could no longer be added.
func (vm *VM) preventExtensions(objRef uint32) {
	vm.maybeMaterializeFuncTail(objRef)
	vm.writeU32(objRef, value.ObjFlagsOff, vm.readU32(objRef, value.ObjFlagsOff)|value.ObjNonExtensible)
	vm.shapeDemote(objRef)
}

// objCountAndExtensible reads the object header's first aligned u64 once, returning the live property
// count (low word) and whether the object is still extensible (high word's ObjNonExtensible bit
// clear). ObjCountOff and ObjFlagsOff are laid out adjacent precisely so the append path — which
// needs both — fetches them in a single load instead of two.
func (vm *VM) objCountAndExtensible(objRef uint32) (count uint32, extensible bool) {
	w := vm.mem.ReadU64(mem.Ref(objRef), value.ObjCountOff)
	return uint32(w), uint32(w>>32)&value.ObjNonExtensible == 0
}

// newObject allocates an empty object cell. Alloc zeroes the body, so count, flags (extensible),
// nextRef, and protoRef are 0 and every entry slot is empty.
func (vm *VM) newObject() (value.Value, error) {
	return vm.newObjectSized(value.ObjBodySize)
}

// newObjectCap allocates an empty plain object sized to hold n known properties (value.PlainCap).
func (vm *VM) newObjectCap(n int) (value.Value, error) {
	return vm.newObjectSized(value.PlainBodySize(value.PlainCap(n)))
}

// newObjectSized allocates an empty object cell with a specific body size (its inline entry
// capacity). Plain objects use value.ObjBodySize (DirectProps slots); function objects use the
// smaller value.FuncObjBodySize (FuncDirectProps slots). The header Size records the capacity so
// directCap recovers it per-cell — no tag or flag distinguishes the two.
func (vm *VM) newObjectSized(bodySize uint32) (value.Value, error) {
	ref, err := vm.mem.Alloc(value.TagObject, bodySize)
	if err != nil {
		return value.Undefined, err
	}
	if vm.objectProto != 0 { // ordinary objects inherit Object.prototype (0 before InstallBuiltins)
		vm.writeU32(ref, value.ObjProtoOff, vm.objectProto)
	}
	return value.NewObject(ref), nil
}

// funcObjCellTotal is a function object's cell size (heap.FuncObjCellTotal), lazyFuncObjCellTotal a
// lazy function's (heap.LazyFuncObjCellTotal).
const (
	funcObjCellTotal     = heap.FuncObjCellTotal
	lazyFuncObjCellTotal = heap.LazyFuncObjCellTotal
)

// directCap is an object cell's inline entry capacity (heap.Heap.DirectCap).
func (vm *VM) directCap(objRef uint32) int { return vm.heap.DirectCap(objRef) }

// directEntryOff is the body offset of objRef's direct entry idx, and whether the cell holds it: an
// object's direct capacity is its cell's, so a cached index is checked against the cell's size.
func (vm *VM) directEntryOff(objRef, idx uint32) (int, bool) {
	eOff := value.ObjEntriesOff + int(idx)*value.PropEntrySize
	return eOff, eOff+value.PropEntrySize <= int(vm.mem.Cell(mem.Ref(objRef)).Size)-mem.CellHeaderSize
}

// objInternal returns an object's internal-data cell ref (0 = a plain object), and
// setObjInternal links one. The internal cell is what makes an object exotic: a FuncCell for a
// function (its [[Call]]), an elements cell for an array, and so on. It rides the cell's
// otherwise-unused slot before the entries (value.ObjInternalOff), so plain objects are
// unchanged.
func (vm *VM) objInternal(objRef uint32) uint32 { return vm.readU32(objRef, value.ObjInternalOff) }

// refValue wraps an object-cell ref as a tagged Value with the correct kind: KindFunction when the
// object is callable (a FuncCell or bound function), else KindObject. Used where a value is
// reconstructed from a raw ref (e.g. reading a [[Prototype]] that may itself be a constructor
// function), so identity comparisons against the original function value hold.
func (vm *VM) refValue(ref uint32) value.Value {
	if cell := vm.objInternal(ref); cell != 0 {
		switch vm.mem.Cell(mem.Ref(cell)).Tag {
		case value.TagFuncCell, value.TagBound, value.TagWrappedFunc:
			return value.NewFunction(ref)
		case value.TagProxy: // a proxy is callable iff its target is (recurse — target may be a proxy)
			if vm.refValue(vm.readU32(cell, value.ProxyTargetOff)).IsFunction() {
				return value.NewFunction(ref)
			}
		}
	}
	return value.NewObject(ref)
}
func (vm *VM) setObjInternal(objRef, cellRef uint32) {
	if vm.objInternal(objRef) != 0 {
		vm.bumpForOfEpoch() // an existing object's internal cell is replaced (dense -> dict); a birth is not
	}
	vm.shapeDemote(objRef)
	vm.writeU32(objRef, value.ObjInternalOff, cellRef)
}

// entryRaw and entryValue read a property entry's stored value (heap.Heap).
func (vm *VM) entryRaw(cellRef uint32, eOff int) value.Value { return vm.heap.EntryRaw(cellRef, eOff) }

func (vm *VM) entryValue(cellRef uint32, eOff int) value.Value {
	return vm.heap.EntryValue(cellRef, eOff)
}

// setEntryValue writes a DATA entry's value in place — or through its shared box, so every alias
// (a cached global box ref, a mapped-arguments parameter, a namespace import) observes it.
//
// This is the single choke point for an in-place VALUE overwrite of an existing entry — the ordinary
// [[Set]] fast path, opSetProp's per-name IC hit, defineOwnProp/defineOwnDesc's value-descriptor
// case, and Reflect.set's createDataOnReceiver all route through it — so it is where a write landing
// on a latch's or protector's probe entry is caught (noteWatchedEntry). objRef owns the entry.
func (vm *VM) setEntryValue(objRef, cellRef uint32, eOff int, v value.Value) {
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched != 0 {
		vm.noteWatchedEntry(objRef, cellRef, eOff)
	}
	if cur := vm.entryRaw(cellRef, eOff); cur.IsBox() {
		vm.writeBox(cur.Ref(), v)
		return
	}
	vm.writeCellValue(cellRef, eOff+value.PropValueOff, v)
}

// noteWatchedEntry is setEntryValue's write to an entry of watched objRef: a named write trips its
// realm's array ToString cell (arraytostring.go), and a write to the for-of fast paths' probes
// (%Array.prototype%[@@iterator], %ArrayIteratorPrototype%.next, see value.ObjForOfProtoPatched, and
// the Map, Set and Iterator ones) or to a promise, species or regexp protector's latches them. Every
// probe is an entry of a watched object, so a write to any other object's entry is to none of them,
// however many realms' probes the entry filter holds.
func (vm *VM) noteWatchedEntry(objRef, cellRef uint32, eOff int) {
	vm.noteArrayChainKey(objRef, vm.readU32(cellRef, eOff+value.PropNameOff))
	a := cellRef + uint32(eOff)
	if a == vm.forOfMethodRefs[value.ForOfAPIterProbeID] || a == vm.forOfMethodRefs[value.ForOfIterNextProbeID] {
		vm.markForOfProtoPatched()
	}
	if a == vm.forOfMapProbes[0] || a == vm.forOfMapProbes[1] {
		vm.markForOfMapProtoPatched()
	}
	if a == vm.forOfSetProbes[0] || a == vm.forOfSetProbes[1] {
		vm.markForOfSetProtoPatched()
	}
	if a == vm.forOfSetProbes[2] {
		vm.markIterSelfPatched()
	}
	if w, bit := entryWatchBit(a); vm.entryWatchBits[w]&bit != 0 {
		if len(vm.forOfAnchors) > 1 { // a second realm exists: the same test against every realm's entries
			vm.forOfAnchorWrite(a)
		}
		vm.notePromiseEntry(a)
	}
}

// entryPayload and allocBox: heap.Heap.
func (vm *VM) entryPayload(cellRef uint32, eOff int) uint32 {
	return vm.heap.EntryPayload(cellRef, eOff)
}

func (vm *VM) allocBox(v value.Value) (uint32, error) { return vm.heap.AllocBox(v) }

// internPropKey is the canonical interned ref for a property name, from the shared intern table
// (heap.Heap.InternPropKey).
func (vm *VM) internPropKey(name string) (uint32, error) {
	slot := vm.cachedKey(name)
	if slot != nil && *slot != 0 {
		return *slot, nil
	}
	ref, err := vm.heap.InternPropKey(name)
	if slot != nil && slot != &vm.lengthKey && err == nil {
		*slot = ref
	}
	return ref, err
}

// cachedKey is the VM's cache of name's interned ref when the engine reads name often enough to keep
// one, nil otherwise. lengthKey is set only by InstallBuiltins, which internedHasKey relies on.
func (vm *VM) cachedKey(name string) *uint32 {
	switch name {
	case "length":
		return &vm.lengthKey
	case "value":
		return &vm.valueKey
	case "done":
		return &vm.doneKey
	case "next":
		return &vm.nextKey
	case "return":
		return &vm.returnKey
	case "name":
		return &vm.nameKey
	case "prototype":
		return &vm.protoKey
	case "constructor":
		return &vm.ctorKey
	case "callee":
		return &vm.calleeKey
	case "set":
		return &vm.setKey
	case "add":
		return &vm.addKey
	case "get":
		return &vm.getKey
	case "then":
		return &vm.thenKey
	case "has":
		return &vm.trapKeys[0]
	case "deleteProperty":
		return &vm.trapKeys[1]
	case "ownKeys":
		return &vm.trapKeys[2]
	case "getOwnPropertyDescriptor":
		return &vm.trapKeys[3]
	case "defineProperty":
		return &vm.trapKeys[4]
	case "getPrototypeOf":
		return &vm.trapKeys[5]
	case "setPrototypeOf":
		return &vm.trapKeys[6]
	case "isExtensible":
		return &vm.trapKeys[7]
	case "preventExtensions":
		return &vm.trapKeys[8]
	case "apply":
		return &vm.trapKeys[9]
	case "construct":
		return &vm.trapKeys[10]
	case arrayIterArrayKey:
		return &vm.iterSlotKeys[0]
	case arrayIterIndexKey:
		return &vm.iterSlotKeys[1]
	case arrayIterKindKey:
		return &vm.iterSlotKeys[2]
	case stringIterStringKey:
		return &vm.iterSlotKeys[3]
	case stringIterIndexKey:
		return &vm.iterSlotKeys[4]
	}
	return nil
}

// propKeyRef returns the canonical interned ref of the property-name constant at idx directly from
// the const pool — the hot-path key for OpGetProp/OpSetProp. Because buildConsts interns each
// StringConst through internPropKey, this const ref IS the canonical interned ref, so it matches
// every other path's ref without a table scan.
func (vm *VM) propKeyRef(idx uint16) (uint32, bool) {
	if uint32(idx) >= vm.numConsts {
		return 0, false
	}
	c := vm.readConst(idx)
	if !c.IsString() {
		return 0, false
	}
	return c.Ref(), true
}

// regKeyRef reads a private-name key held in register `reg`: a string value whose ref is the private
// element's key, loaded into the register by the compiler (the compile-time mangled key constant or a
// per-class-evaluation key string).
func (vm *VM) regKeyRef(frame mem.Ref, reg uint16) (uint32, bool) {
	k := vm.getReg(frame, reg)
	if !k.IsString() {
		return 0, false
	}
	return k.Ref(), true
}

// propKeyOf resolves a computed property key to its entry key-ref: a symbol uses its own cell ref
// (a symbol-keyed property — distinct from any string key), anything else is ToString'd + interned.
func (vm *VM) propKeyOf(k value.Value) (uint32, error) {
	if k.IsSymbol() {
		return k.Ref(), nil
	}
	// ToPropertyKey: ToPrimitive(string) (invoking a user toString/valueOf/@@toPrimitive); a symbol
	// result keys by ref, anything else is ToString'd and interned.
	p, err := vm.toPrimitiveErr(k, hintString)
	if err != nil {
		return 0, err
	}
	switch {
	case p.IsSymbol():
		return p.Ref(), nil
	case p.IsString():
		return vm.heap.InternPropKeyRef(p.Ref())
	case p.IsNumber():
		if ref, ok := vm.smallIntStrRef(p.Number()); ok {
			return ref, nil
		}
		if idx, ok := canonicalIndexNumber(p.Number()); ok {
			return vm.indexKey(idx)
		}
		var buf [32]byte
		return vm.internPropKey(string(value.AppendNumber(buf[:0], p.Number())))
	}
	return vm.internPropKey(vm.toString(p))
}

// propKeyArg resolves a reflective property-key argument (Object.defineProperty / descriptor /
// hasOwnProperty / propertyIsEnumerable) to its entry keyRef plus the string form. A symbol rides
// the entry chain by ref and has an empty string form — the array index/length fast paths key off
// that string, and never apply to a symbol.
func (vm *VM) propKeyArg(k value.Value) (keyRef uint32, name string, err error) {
	if k.IsSymbol() {
		return k.Ref(), "", nil
	}
	// ToPropertyKey: ToPrimitive(arg, string) — runs a user toString/valueOf/@@toPrimitive and may
	// throw — then a Symbol result keeps its identity (a symbol key), else ToString.
	prim, err := vm.toPrimitiveErr(k, hintString)
	if err != nil {
		return 0, "", err
	}
	if prim.IsSymbol() {
		return prim.Ref(), "", nil
	}
	name = vm.toString(prim)
	keyRef, err = vm.internPropKey(name)
	return keyRef, name, err
}

// forEachEntry visits an object's live entries in order (heap.Heap.ForEachEntry).
func (vm *VM) forEachEntry(objRef uint32, fn func(cellRef uint32, eOff int, nameRef uint32) bool) {
	vm.heap.ForEachEntry(objRef, fn)
}

// makeAccessor allocates a getter/setter cell (each undefined when absent).
func (vm *VM) makeAccessor(getter, setter value.Value) (uint32, error) {
	cell, err := vm.mem.Alloc(value.TagAccessor, value.AccessorBodySize)
	if err != nil {
		return 0, err
	}
	vm.mem.WriteSlot(mem.Ref(cell)+mem.CellHeaderSize+value.AccessorGetterOff, getter.Pair())
	vm.mem.WriteSlot(mem.Ref(cell)+mem.CellHeaderSize+value.AccessorSetterOff, setter.Pair())
	return cell, nil
}

// defineAccessor installs keyRef on objRef as an accessor property with the given getter/setter
// (undefined when absent) and attribute flags (PropAccessor forced on, the writable bit cleared —
// accessors have no [[Writable]]). An existing entry is repurposed: its value ref points at the
// accessor cell instead of a value box. Used by Object.defineProperty and object-literal accessors.
func (vm *VM) defineAccessor(objRef, keyRef uint32, getter, setter value.Value, flags uint32) error {
	if vm.isPrivateSymRef(keyRef) {
		return vm.privateSymDefineOrThrow(objRef, keyRef, descFields{hasGet: true, getter: getter, hasSet: true, setter: setter,
			hasConfig: true, configurable: flags&value.PropConfigurable != 0})
	}
	if vm.taGetterKey(keyRef) {
		vm.noteTALength(objRef)
	}
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched != 0 { // every protocol's objects are watched
		if vm.forOfArrayWatched(objRef) {
			// Converting @@iterator or .next to an accessor (whichever key this is) revokes the for-of
			// fast path's right to trust a plain data-property probe there — see value.ObjForOfProtoPatched.
			vm.markForOfProtoPatched()
		}
		if vm.forOfMapWatched(objRef) {
			vm.markForOfMapProtoPatched() // the same, for the Map protocol's two objects
		}
		if vm.forOfSetWatched(objRef) {
			vm.markForOfSetProtoPatched() // and the Set protocol's
		}
		if vm.forOfIterSelfWatched(objRef) {
			vm.markIterSelfPatched() // and what a collection iterator's GetIterator reads
		}
		vm.noteArrayChainKey(objRef, keyRef)
	}
	flags = (flags &^ value.PropWritable) | value.PropAccessor
	fCell, fOff, _, found := vm.ownEntry(objRef, keyRef) // hash-indexed objects probe O(1)
	if !found && !vm.isExtensible(objRef) {
		return vm.throwType("Cannot define property " + vm.mem.ReadString(keyRef) + ", object is not extensible")
	}
	if found && (objRef == vm.globalObj || vm.watchedForGlobals(objRef)) {
		vm.bumpGlobalGen() // a data entry repurposed as an accessor: a cached box hit must not skip the getter
	}
	cell, err := vm.makeAccessor(getter, setter)
	if err != nil {
		return err
	}
	vm.notePromiseObject(objRef)
	if found {
		vm.writeCellValue(fCell, fOff+value.PropValueOff, value.Value{Kind: 0, Payload: uint64(cell)})
		vm.writeU32(fCell, fOff+value.PropFlagsOff, flags)
		vm.heap.ShapeReattr(objRef, fCell, fOff)
		return nil
	}
	count := vm.readU32(objRef, value.ObjCountOff)
	cellRef, eOff, err := vm.appendSlot(objRef, count)
	if err != nil {
		return err
	}
	vm.writeU32(cellRef, eOff+value.PropNameOff, keyRef)
	vm.writeCellValue(cellRef, eOff+value.PropValueOff, value.Value{Kind: 0, Payload: uint64(cell)})
	vm.writeU32(cellRef, eOff+value.PropFlagsOff, flags)
	vm.writeU32(objRef, value.ObjCountOff, count+1)
	if err := vm.objHashAfterAppend(objRef, keyRef, cellRef, eOff, count+1); err != nil {
		return err
	}
	return nil
}

// defineAccessorHalf sets the getter (isGetter) or setter half of keyRef's accessor property on
// objRef to fn, preserving the other half if the key is already an accessor — the object-literal
// `{ get x(){}, set x(v){} }` install. The accessor is enumerable + configurable.
func (vm *VM) defineAccessorHalf(objRef, keyRef uint32, fn value.Value, isGetter bool) error {
	getter, setter := value.Undefined, value.Undefined
	if eCell, eOff, fl, found := vm.ownEntry(objRef, keyRef); found {
		if fl&value.PropConfigurable == 0 {
			// DefinePropertyOrThrow with an accessor descriptor over a NON-configurable property is
			// rejected: a data property can't convert to an accessor, and a non-configurable accessor's
			// halves are fixed. (Class accessors stay configurable during the get+set merge, so a normal
			// `{ get x(){}, set x(){} }` is unaffected.) `class C { static get ['prototype'](){} }` hits this.
			return vm.throwType("Cannot redefine property: " + vm.keyName(keyRef))
		}
		if fl&value.PropAccessor != 0 {
			acc := vm.entryPayload(eCell, eOff)
			getter, setter = vm.accessorGetter(acc), vm.accessorSetter(acc)
		}
	}
	if isGetter {
		getter = fn
	} else {
		setter = fn
	}
	return vm.defineAccessor(objRef, keyRef, getter, setter, value.DefaultDataAttrs)
}

// ownEntry finds an OWN PROPERTY keyRef (no prototype walk), returning its entry locator
// (cell + body offset — read the value via entryValue/entryPayload), flags, and whether found.
//
// It steps over PropPrivate entries. An internal slot is NOT a property (9.1/10.1), yet the VM stores
// its own slots (Map/Set/iterator state, [[WeakRefTarget]], FinalizationRegistry cells, boxed Intl
// data, ...) as PropPrivate entries keyed by an ORDINARY interned string ("\x00WeakRefTarget"), and
// script can intern that exact name. Without the filter an ordinary [[Get]]/[[Set]]/[[Delete]]/
// [[HasProperty]]/[[GetOwnProperty]] would reach, and could clobber, the engine's own state.
//
// Because ownEntry misses a private entry, an ordinary [[Set]] of the slot's NAME appends a SECOND,
// ordinary entry under the same key ref (the spec's outcome; the slot is untouched). Both lookups must
// therefore SKIP-AND-CONTINUE, not stop at the first name match.
//
// Callers that deliberately want the private element (a class `#x` method/accessor, and the
// accessor-half merge that installs one) use ownEntryAny.
func (vm *VM) ownEntry(objRef, keyRef uint32) (entryCell uint32, entryOff int, flags uint32, found bool) {
	if vm.isPrivateSymRef(keyRef) {
		return vm.ownEntryOf(objRef, keyRef, 0) // a private symbol's element is an own property to a query by it
	}
	return vm.ownEntryOf(objRef, keyRef, value.PropPrivate)
}

// ownEntryAny is ownEntry without the private filter: it finds an own entry of EITHER kind. Its only
// callers are the two private-element paths — privateMethod's brand check and
// definePrivateAccessorHalf, which merges the get+set halves of a private accessor onto the entry the
// first half installed (private.go).
//
// defineAccessor and defineAccessorHalf deliberately do NOT use it: an ordinary accessor definition
// (Object.defineProperty / OpDefineGetter) must never find, and so never repurpose, an internal slot.
// That is why definePrivateAccessorHalf is a separate path.
func (vm *VM) ownEntryAny(objRef, keyRef uint32) (entryCell uint32, entryOff int, flags uint32, found bool) {
	return vm.ownEntryOf(objRef, keyRef, 0)
}

// ownEntryOf is the shared own-entry lookup; skipFlags names entry flags that make an entry
// invisible (see ownEntry/ownEntryAny).
func (vm *VM) ownEntryOf(objRef, keyRef, skipFlags uint32) (entryCell uint32, entryOff int, flags uint32, found bool) {
	// A lazy function has deferred its [length, name] (FuncFlagLazyMeta) or its [prototype, caller,
	// arguments] (FuncFlagLazyTail) own props; materialize them before a lookup of one of those keys can
	// miss. Gated on the key so ordinary lookups pay 5 compares.
	switch {
	case vm.isTailKey(keyRef):
		if cell := vm.lazyFuncCell(objRef, value.FuncFlagLazyTail); cell != 0 {
			vm.materializeFuncTail(objRef, cell) // OOM is terminal; flag stays set for a retry
		}
	case keyRef == vm.lengthKeyRef() || keyRef == vm.nameKeyRef():
		vm.maybeMaterializeFuncMeta(objRef)
	}
	return vm.heap.OwnEntry(objRef, keyRef, skipFlags)
}

// clearOwnEnum clears the [[Enumerable]] bit of an OWN property keyRef on objRef in place (no
// prototype walk; a no-op if the property is absent). It is the non-enumerable half of a class
// member install (OpClearEnum/OpClearEnumIndex): the define op creates the property enumerable, and
// this clears the bit afterward, so class methods/accessors are non-enumerable while object-literal
// members stay enumerable.
func (vm *VM) clearOwnEnum(objRef, keyRef uint32) {
	if cellRef, eOff, flags, found := vm.ownEntry(objRef, keyRef); found {
		vm.writeU32(cellRef, eOff+value.PropFlagsOff, flags&^value.PropEnumerable)
		vm.heap.ShapeReattr(objRef, cellRef, eOff)
	}
}

// lookupMember walks objRef's prototype chain for keyRef, returning the entry locator, the entry
// flags, and whether found.
func (vm *VM) lookupMember(objRef, keyRef uint32) (entryCell uint32, entryOff int, flags uint32, found bool) {
	for objRef != 0 {
		if entryCell, entryOff, flags, found = vm.ownEntry(objRef, keyRef); found {
			return
		}
		objRef = vm.readU32(objRef, value.ObjProtoOff)
	}
	return
}

// readMember reads keyRef off objRef (own + inherited) with recv as the accessor receiver: a data
// property yields its stored value; an accessor invokes its getter with this = recv (undefined when
// there is no getter).
// exoticOwnValue returns an exotic OWN data property of objRef that is not stored in the entry chain:
// an array's dense element (idx in [0, cap) ∩ [0, length)) or its `length`, and a String wrapper's
// indexed character (idx < string length) or its `length`. ok is false when objRef has no such exotic
// property for keyRef (a sparse array index in [cap, length) is a real entry, so it is left to the
// chain scan). The flags are not reported — callers needing the descriptor use getOwnProp.
func (vm *VM) exoticOwnValue(objRef, keyRef uint32) (value.Value, bool) {
	if vm.isSymbolKey(keyRef) {
		return value.Undefined, false // a symbol is never an array index/length or a string-wrapper char
	}
	if cell, isDict := vm.arrayInternal(objRef); cell != 0 {
		// By-ref key checks: entry-chain keys are canonically interned, so "length" is a ref compare
		// (the ownEntry invariant) and the index parse reads the key cell in place — no ReadString per
		// prototype level.
		if vm.lengthKey == 0 {
			vm.lengthKey, _ = vm.internPropKey("length")
		}
		if keyRef == vm.lengthKey {
			return value.Number(float64(vm.readU32(cell, value.ElemLengthOff))), true
		}
		if idx, ok := vm.canonicalIndexKeyRef(keyRef); ok {
			if isDict {
				v, _, found := vm.dictGet(cell, idx)
				return v, found
			}
			if idx < vm.readU32(cell, value.ElemCapOff) && idx < vm.readU32(cell, value.ElemLengthOff) {
				if vm.rawSlot(cell, idx).IsMissing() {
					return value.Undefined, false // a hole is not an own property — continue up the chain
				}
				return vm.elemAt(cell, idx), true
			}
		}
		return value.Undefined, false
	}
	if prim, ok := vm.boxedPrimitive(objRef); ok && prim.IsString() {
		name := vm.mem.ReadString(keyRef)
		if name == "length" {
			return value.Number(float64(vm.strUnitLen(prim.Ref()))), true
		}
		if idx, ok := canonicalIndexString(name); ok {
			if u, inRange, _ := arenastr.UnitAt(vm.mem, prim.Ref(), int(idx)); inRange {
				if ch, err := arenastr.FromUnit(vm.mem, u); err == nil {
					return value.NewString(ch), true
				}
			}
		}
	}
	return value.Undefined, false
}

// exoticDataProp is exoticOwnValue's [[Writable]] half, for [[Set]]: whether objRef holds keyRef as
// an own data property outside its entry chain, and whether it may be written.
func (vm *VM) exoticDataProp(objRef, keyRef uint32) (writable, found bool) {
	if !vm.hasExoticSetKeys(objRef) || vm.isSymbolKey(keyRef) {
		return false, false
	}
	if cell, isDict := vm.arrayInternal(objRef); cell != 0 {
		if keyRef == vm.lengthKeyRef() {
			return vm.arrayLengthWritable(cell), true
		}
		idx, ok := vm.canonicalIndexKeyRef(keyRef)
		if !ok {
			return false, false
		}
		if isDict {
			_, flags, found := vm.dictGet(cell, idx)
			return flags&value.PropWritable != 0, found
		}
		if idx >= vm.readU32(cell, value.ElemLengthOff) || idx >= vm.readU32(cell, value.ElemCapOff) || vm.rawSlot(cell, idx).IsMissing() {
			return false, false // a named entry, if anything
		}
		return vm.elemFlags(cell, idx)&value.PropWritable != 0, true
	}
	if n, isBox := vm.boxedStringUnitLen(objRef); isBox {
		if keyRef == vm.lengthKeyRef() {
			return false, true
		}
		idx, ok := vm.canonicalIndexKeyRef(keyRef)
		return false, ok && int(idx) < n
	}
	return false, false
}

// boxedStringIndexValue returns the single-code-unit String at an IN-RANGE integer index of a String
// exotic object — its StringGetOwnProperty own property, which lives in [[StringData]] and never in
// the entry chain — and whether objRef/keyRef is that shape at all. "length" is an ordinary own
// property on the wrapper and is deliberately not reported here.
func (vm *VM) boxedStringIndexValue(objRef, keyRef uint32) (value.Value, bool) {
	n, isStr := vm.boxedStringUnitLen(objRef)
	if !isStr || vm.isSymbolKey(keyRef) {
		return value.Undefined, false
	}
	if idx, ok := canonicalIndexString(vm.mem.ReadString(keyRef)); !ok || int(idx) >= n {
		return value.Undefined, false
	}
	return vm.exoticOwnValue(objRef, keyRef)
}

// boxedStringUnitLen returns the UTF-16 code-unit length of a boxed String object's [[StringData]]
// (the count of its exotic indexed own properties), or ok=false when objRef is not a boxed string.
func (vm *VM) boxedStringUnitLen(objRef uint32) (int, bool) {
	if prim, ok := vm.boxedPrimitive(objRef); ok && prim.IsString() {
		return wtf8.CountUnits(vm.strViewBE(prim.Ref())), true
	}
	return 0, false
}

func (vm *VM) readMember(recv value.Value, objRef, keyRef uint32) (value.Value, error) {
	if vm.isPrivateSymRef(keyRef) {
		return vm.privateSymRead(vm.refValue(objRef), keyRef, recv)
	}
	// Walk the prototype chain a level at a time so a Proxy link (the receiver itself, a nested target,
	// or an ancestor) consults its get trap with the original receiver rather than being skipped. Past
	// the receiver the chain cache may answer for the rest of the walk (chainProbe), and a walk that
	// gets there records its answer (chainFill).
	start := uint32(0)
	for o := objRef; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if start == 0 && o != objRef {
			start = o
			if v, ok, err := vm.chainProbe(recv, o, keyRef); ok {
				return v, err
			}
		}
		// A level with no internal cell, or a function's, is no proxy, typed array, array or boxed
		// primitive: only its entries answer.
		exotic := false
		if in := vm.objInternal(o); in != 0 && vm.mem.Cell(mem.Ref(in)).Tag != value.TagFuncCell {
			exotic = true
			if t, h, ok := vm.proxyParts(o); ok {
				return vm.proxyGet(t, h, keyRef, recv)
			}
		}
		// Module Namespace [[Get]] on a DEFERRED namespace consults GetModuleExportsList, which evaluates
		// the module first — unless the key is symbol-like. The level check (not just the receiver) is what
		// makes an inherited read — `Object.create(ns).foo`, `super[k]` with a namespace home object —
		// trigger too, exactly as walking to the namespace's own [[Get]] would. This is the engine's
		// hottest loop, so the "has this VM ever made one" flag is tested HERE rather than inside
		// deferredTouch: a program with no deferred import pays a predictable branch, not a call.
		if vm.anyDeferredNs {
			if err := vm.deferredTouch(o, keyRef); err != nil {
				return value.Undefined, err
			}
		}
		// An Integer-Indexed exotic's [[Get]] (10.4.5.4) forks on the KEY ahead of OrdinaryGet: a
		// canonical numeric index string is TypedArrayGetElement and the walk STOPS there — an index
		// that is out of range, on a detached buffer, or numeric-but-not-an-index ("-0", "1.5") reads
		// undefined and must never fall through to the prototype chain. This does not ride along in
		// exoticOwnValue below because that reports own DATA properties and has no error channel, while
		// decoding a BigInt64/BigUint64 element allocates.
		//
		// getMember carries the same fork for its Go-string key, which is why `t[0]` always worked.
		// Every read that arrives as an INTERNED KEY did not: getMemberValue's array arm does not match
		// a typed array, so it falls through to here — and here answered undefined. That is
		// Reflect.get(t, "0"), Object.assign's per-key source read (which then copied undefined over
		// every index — the keys were right, the values were not), JSON's by-ref member read, and any
		// read INHERITED from a typed array, e.g. Object.create(t)[0].
		if exotic {
			if ta := vm.typedArrayParts(o); ta != 0 && !vm.isSymbolKey(keyRef) {
				// The receiver's length, byteLength, byteOffset or buffer, while the getter protector
				// proves the walk ends at the intrinsic getter: its body, with no call.
				if o == objRef && recv.IsObjectLike() && recv.Ref() == objRef {
					if f := vm.taIntrinsicGetter(o, keyRef); f != nil {
						return f(vm, recv, nil)
					}
				}
				if numIdx, ok := canonicalNumericIndex(vm.keyIndexView(keyRef)); ok {
					if !vm.validIntegerIndex(ta, numIdx) {
						return value.Undefined, nil
					}
					return vm.typedArrayGet(ta, uint32(numIdx))
				}
			}
			// Exotic own data properties at this level — an array's dense elements + length, or a String
			// wrapper's indexed characters + length — are not in the entry chain, so check them first
			// (this makes them resolve through the prototype chain too, e.g. an object whose proto is an
			// array).
			if v, ok := vm.exoticOwnValue(o, keyRef); ok {
				return v, nil
			}
		}
		eCell, eOff, flags, found := vm.ownEntry(o, keyRef)
		if !found {
			continue
		}
		if start != 0 {
			vm.chainFill(start, o, keyRef, eCell, eOff)
		}
		if flags&value.PropAccessor != 0 {
			getter := vm.accessorGetter(vm.entryPayload(eCell, eOff))
			if !getter.IsFunction() {
				return value.Undefined, nil
			}
			return vm.callGetter(getter, recv)
		}
		v := vm.entryValue(eCell, eOff)
		if v.IsMissing() && vm.isNamespace(o) {
			// Module Namespace [[Get]] step 12 is `? targetEnvRec.GetBindingValue(binding.[[BindingName]],
			// true)` — a ReferenceError when that binding is still uninitialized. A namespace entry aliases
			// the target module's binding box, so an export in its TDZ reads back as the Missing sentinel.
			// The flag lookup only runs once a property has read as Missing, which no ordinary object does.
			return value.Undefined, vm.throwRef("Cannot access '" + vm.mem.ReadString(keyRef) + "' before initialization")
		}
		return v, nil
	}
	if start != 0 {
		vm.chainFill(start, 0, keyRef, 0, 0)
	}
	return value.Undefined, nil
}

// invokeSetter calls an accessor's setter with this = recv and the assigned value; a missing setter
// is a sloppy-mode no-op (the strict-mode TypeError is a later refinement).
func (vm *VM) invokeSetter(accessorCell uint32, recv, v value.Value) error {
	_, err := vm.invokeSetterResult(accessorCell, recv, v)
	return err
}

// invokeSetterResult calls an accessor's setter and reports whether one existed: a setter-less
// accessor is a failed [[Set]] (false → a strict-mode TypeError).
func (vm *VM) invokeSetterResult(accessorCell uint32, recv, v value.Value) (bool, error) {
	setter := vm.accessorSetter(accessorCell)
	if !setter.IsFunction() || vm.isLegacyAcc(accessorCell) { // a legacy caller/arguments is read-only data
		return false, nil
	}
	_, err := vm.call1(setter, recv, v)
	return true, err
}

// getProp returns the value of a DATA property keyRef on objRef, walking the prototype chain, and
// whether it was found. It does NOT invoke accessor getters (it has no receiver/error channel) —
// an accessor reads as undefined here; value reads that must run getters go through readMember.
func (vm *VM) getProp(objRef, keyRef uint32) (value.Value, bool) {
	eCell, eOff, flags, found := vm.lookupMember(objRef, keyRef)
	if !found {
		return value.Undefined, false
	}
	if flags&value.PropAccessor != 0 {
		return value.Undefined, true
	}
	return vm.entryValue(eCell, eOff), true
}

// setProp sets property keyRef on the object at objRef to v. An existing property's box is
// overwritten in place (no allocation); a new property allocates a box and appends an
// entry at index count, linking a fresh extension cell when the current block fills.
func (vm *VM) setProp(objRef, keyRef uint32, v value.Value) error {
	_, err := vm.setPropResult(objRef, keyRef, v)
	return err
}

// setPropResult is setProp reporting whether the [[Set]] succeeded: false when the assignment is a
// silent no-op in sloppy mode (a non-writable data property — own or inherited, a setter-less
// accessor, or a new property on a non-extensible object). The strict-mode set paths turn a false
// into a TypeError; sloppy callers ignore it.
func (vm *VM) setPropResult(objRef, keyRef uint32, v value.Value) (bool, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxySet(t, h, keyRef, v, vm.refValue(objRef))
	}
	if vm.isNamespace(objRef) {
		return false, nil // a Module Namespace's [[Set]] always fails (exports are read-only from outside)
	}
	if eCell, eOff, flags, found := vm.ownEntry(objRef, keyRef); found {
		if flags&value.PropAccessor != 0 {
			return vm.invokeSetterResult(vm.entryPayload(eCell, eOff), value.NewObject(objRef), v) // own accessor setter
		}
		if flags&value.PropWritable == 0 {
			return false, nil // a non-writable data property: the assignment is ignored (sloppy)
		}
		vm.setEntryValue(objRef, eCell, eOff, v)
		return true, nil
	}
	return vm.setInherited(objRef, keyRef, v)
}

// setInherited is setPropResult for a keyRef objRef (an ordinary object) has no own property by: an
// inherited accessor setter fires; an inherited non-writable data property blocks the write;
// otherwise the value shadows into a fresh own data property. A key the chain cache holds absent
// from the receiver's prototype on needs no walk, and a walk that finds it nowhere records that.
func (vm *VM) setInherited(objRef, keyRef uint32, v value.Value) (bool, error) {
	proto := vm.readU32(objRef, value.ObjProtoOff)
	if !vm.chainAbsent(proto, keyRef) {
		p := proto
		for ; p != 0; p = vm.readU32(p, value.ObjProtoOff) {
			if t, h, ok := vm.proxyParts(p); ok { // an inherited proxy: its [[Set]] trap, with the original receiver
				return vm.proxySet(t, h, keyRef, v, vm.refValue(objRef))
			}
			// A TypedArray reached via the prototype walk follows its integer-indexed exotic [[Set]]: the
			// Receiver (objRef) differs from O (it's an inherited TA), so an invalid index is a silent
			// success (no coercion, no consulting %TypedArray.prototype%'s accessors), a valid one shadows
			// onto the Receiver as a fresh own data property (break).
			if ta := vm.typedArrayParts(p); ta != 0 && !vm.isSymbolKey(keyRef) {
				if numIdx, ok := canonicalNumericIndex(vm.keyIndexView(keyRef)); ok {
					if !vm.validIntegerIndex(ta, numIdx) {
						return true, nil
					}
					break
				}
			}
			if writable, found := vm.exoticDataProp(p, keyRef); found {
				if !writable {
					return false, nil
				}
				break
			}
			if eCell, eOff, flags, found := vm.ownEntry(p, keyRef); found {
				if flags&value.PropAccessor != 0 {
					acc := vm.entryPayload(eCell, eOff)
					if vm.isLazyDataGetter(vm.accessorGetter(acc)) {
						if !vm.accessorSetter(acc).IsFunction() {
							return false, nil // an inherited read-only one blocks the write
						}
						break // an inherited writable lazy data property: shadow it
					}
					return vm.invokeSetterResult(acc, value.NewObject(objRef), v)
				}
				if flags&value.PropWritable == 0 {
					return false, nil // can't shadow an inherited read-only data property
				}
				break
			}
		}
		if p == 0 && proto != 0 {
			vm.chainFill(proto, 0, keyRef, 0, 0)
		}
	}
	// Append a fresh own data property — but only if the object is still extensible. The count (to
	// place the entry) and the extensible flag are the header's first aligned u64, so one load yields
	// both; a non-extensible object can't gain the property (false → strict TypeError).
	count, extensible := vm.objCountAndExtensible(objRef)
	if !extensible {
		return false, nil
	}
	if err := vm.appendPropAt(objRef, keyRef, v, value.DefaultDataAttrs, count); err != nil {
		return false, err
	}
	return true, nil
}

// setWithReceiver implements [[Set]](target, P, V, Receiver) — OrdinarySetWithOwnDescriptor — for
// Reflect.set, which exposes the Receiver argument the ordinary o.p=v path never separates from the
// target. The found descriptor comes from target's chain, but a data write (or property creation)
// lands on Receiver, and an accessor setter runs with this=Receiver.
func (vm *VM) setWithReceiver(target value.Value, keyRef uint32, v, receiver value.Value) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return vm.privateSymSet(target, keyRef, v, receiver)
	}
	if vm.isNamespace(target.Ref()) {
		return false, nil // a Module Namespace's [[Set]] always fails (exports are read-only from outside)
	}
	for cur := target.Ref(); cur != 0; cur = vm.readU32(cur, value.ObjProtoOff) {
		if t, h, ok := vm.proxyParts(cur); ok { // a proxy on the chain: its [[Set]] trap, with Receiver
			return vm.proxySet(t, h, keyRef, v, receiver)
		}
		// TypedArray integer-indexed exotic [[Set]]: a canonical numeric index on a typed array anywhere
		// in the chain (the target itself or a TA reached via the prototype walk) never consults a further
		// prototype. SameValue(O, Receiver) → TypedArraySetElement (coerce, an out-of-bounds index no-ops);
		// a different Receiver falls to OrdinarySet — an invalid index is a silent success (no coercion), a
		// valid one writes through the Receiver's [[DefineOwnProperty]] (break → createDataOnReceiver).
		if ta := vm.typedArrayParts(cur); ta != 0 && !vm.isSymbolKey(keyRef) {
			name := vm.keyIndexName(keyRef)
			if numIdx, ok := canonicalNumericIndex(name); ok {
				if receiver.IsObjectLike() && cur == receiver.Ref() { // SameValue(O, Receiver)
					if idx, isIdx := canonicalIndexString(name); isIdx {
						if err := vm.typedArraySet(ta, idx, v); err != nil {
							return false, err
						}
						return !vm.taImmutableIndex(ta, idx), nil
					}
					return true, vm.typedArraySet(ta, vm.taLength(ta), v) // canonical non-index: coerce, then no-op
				}
				if !vm.validIntegerIndex(ta, numIdx) {
					return true, nil
				}
				break // valid index, different Receiver → the write lands on the Receiver
			}
		}
		if writable, found := vm.exoticDataProp(cur, keyRef); found {
			if !writable {
				return false, nil
			}
			break
		}
		eCell, eOff, flags, found := vm.ownEntry(cur, keyRef)
		if !found {
			continue
		}
		if flags&value.PropAccessor != 0 {
			acc := vm.entryPayload(eCell, eOff)
			if !(receiver.IsObjectLike() && receiver.Ref() == cur) && vm.isLazyDataGetter(vm.accessorGetter(acc)) {
				if !vm.accessorSetter(acc).IsFunction() {
					return false, nil // a read-only lazy data property blocks the write
				}
				break // a writable lazy data property: the write lands on the Receiver
			}
			return vm.invokeSetterResult(acc, receiver, v) // setter this = Receiver
		}
		if flags&value.PropWritable == 0 {
			return false, nil // a non-writable data property anywhere on the chain blocks the write
		}
		break // a writable data property → write lands on the Receiver
	}
	return vm.createDataOnReceiver(keyRef, v, receiver)
}

// createDataOnReceiver is OrdinarySetWithOwnDescriptor steps 3.b–3.e: the value write lands on the
// Receiver — updating a writable own data property or creating one — and fails on a non-object
// receiver, an existing accessor, or an existing non-writable property.
func (vm *VM) createDataOnReceiver(keyRef uint32, v, receiver value.Value) (bool, error) {
	if !receiver.IsObjectLike() {
		return false, nil
	}
	rref := receiver.Ref()
	if t, h, ok := vm.proxyParts(rref); ok {
		// OrdinarySetWithOwnDescriptor 3.c–3.e on a proxy Receiver: consult its [[GetOwnProperty]] first,
		// then either redefine the existing data property's value or CreateDataProperty — so the receiver
		// proxy's gOPD trap runs before its defineProperty trap (and an existing accessor / non-writable
		// data property correctly rejects the write).
		existing, err := vm.proxyGetOwnProperty(t, h, keyRef)
		if err != nil {
			return false, err
		}
		t, h, _ = vm.proxyParts(rref) // the trap may have revoked it
		if existing != value.Undefined {
			if hasG, _ := vm.descGet(existing, "get"); hasG { // accessor descriptor
				return false, nil
			}
			if hasS, _ := vm.descGet(existing, "set"); hasS {
				return false, nil
			}
			if hasW, wv := vm.descGet(existing, "writable"); hasW && !vm.toBoolean(wv) { // non-writable data
				return false, nil
			}
			// valueDesc = { [[Value]]: V } — a partial descriptor RECORD the target merges, not an object:
			// an object would walk the prototype chain for an inherited "value" setter and "get"/"set".
			// See proxyDefineOwnPropertyWith.
			rec := descFields{hasValue: true, value: v}
			return vm.proxyDefineOwnPropertyWith(t, h, keyRef, value.Undefined, &rec)
		}
		// CreateDataProperty(Receiver, P, V): a full data descriptor RECORD, for the same reason.
		rec := dataDescriptor(v)
		return vm.proxyDefineOwnPropertyWith(t, h, keyRef, value.Undefined, &rec)
	}
	// Step 2.c, Receiver.[[GetOwnProperty]](P): on a Module Namespace it is defined via [[Get]], so an
	// export still in its TDZ throws a ReferenceError here, and a deferred namespace evaluates.
	if err := vm.nsOwnPropertyGuard(rref, keyRef); err != nil {
		return false, err
	}
	if ta := vm.typedArrayParts(rref); ta != 0 && !vm.isSymbolKey(keyRef) { // TypedArray receiver: [[DefineOwnProperty]] (invalid index → false, no coercion)
		if idx, ok := canonicalNumericIndex(vm.keyIndexView(keyRef)); ok {
			return vm.typedArrayDefineIndex(ta, idx, dataDescriptor(v))
		}
	}
	if writable, found := vm.exoticDataProp(rref, keyRef); found {
		if !writable {
			return false, nil
		}
		// valueDesc alone: a full data descriptor would redefine the attributes.
		return vm.defineOwnDesc(rref, keyRef, vm.keyName(keyRef), descFields{hasValue: true, value: v})
	}
	if eCell, eOff, flags, found := vm.ownEntry(rref, keyRef); found {
		if flags&value.PropAccessor != 0 || flags&value.PropWritable == 0 {
			return false, nil
		}
		vm.setEntryValue(rref, eCell, eOff, v) // valueDesc = {[[Value]]: V}: an existing writable data prop keeps its attrs
		return true, nil
	}
	// CreateDataProperty(Receiver, P, V) via [[DefineOwnProperty]] — array-exotic (an index updates
	// "length"), String-wrapper and non-extensible rules all live in defineOwnDesc.
	return vm.defineOwnDesc(rref, keyRef, vm.keyName(keyRef), dataDescriptor(v))
}

// appendProp adds a new property (keyRef→v with the given attribute flags) at the end of the
// entry chain: allocate a value box, write the (name, box, flags) entry at index count, and
// bump the count. The caller guarantees keyRef is not already present. Extensibility is NOT
// checked here — callers that must honor [[Extensible]] gate the append themselves (setProp
// silently, the Object.defineProperty seam with a TypeError).
func (vm *VM) appendProp(objRef, keyRef uint32, v value.Value, flags uint32) error {
	return vm.appendPropAt(objRef, keyRef, v, flags, vm.readU32(objRef, value.ObjCountOff))
}

// appendPropAt is appendProp with the live count already in hand — for the append path that has
// just read the header's count+flags u64 (setProp) and need not re-read the count.
func (vm *VM) appendPropAt(objRef, keyRef uint32, v value.Value, flags, count uint32) error {
	v, err := vm.scopeSlot(objRef, v)
	if err != nil {
		return err
	}
	cellRef, eOff, err := vm.heap.WriteEntry(objRef, count, keyRef, v, flags)
	if err != nil {
		return err
	}
	vm.notePromiseObject(objRef)
	if err := vm.objHashAfterAppend(objRef, keyRef, cellRef, eOff, count+1); err != nil {
		return err
	}
	if objRef == vm.globalLexicalObj {
		// A new lexical binding SHADOWS the global object record (GetBindingValue order): a cached
		// free-global box for the same name must stop hitting. (A globalObj append needs no bump —
		// a name that wasn't own was never cached, and the recache re-validates live.)
		vm.bumpGlobalGen()
	}
	return nil
}

// scopeSlot is what a new data entry of objRef holds for v. A scope object's (global/global-lexical/
// module-scope) data properties are always SHARED slots, as V8's global object keeps a PropertyCell
// per property: the global box cache hands their box refs to lowered code, so a binding's storage
// stays addressable across overwrites. Everything else stores the value inline — no allocation.
func (vm *VM) scopeSlot(objRef uint32, v value.Value) (value.Value, error) {
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjBoxedProps == 0 {
		return v, nil
	}
	box, err := vm.allocBox(v)
	if err != nil {
		return value.Undefined, err
	}
	return value.NewBox(box), nil
}

// appendPropBox appends keyRef → (the EXISTING value box boxRef) with flags, at the live count.
// Unlike appendProp it does NOT allocate a fresh box: the entry SHARES boxRef, so writes through
// either reference are mutually visible. Used to alias a mapped arguments index to its parameter's
// binding box (CreateMappedArgumentsObject).
func (vm *VM) appendPropBox(objRef, keyRef, boxRef, flags uint32) error {
	count := vm.readU32(objRef, value.ObjCountOff)
	cellRef, eOff, err := vm.heap.WriteEntry(objRef, count, keyRef, value.NewBox(boxRef), flags)
	if err != nil {
		return err
	}
	vm.notePromiseObject(objRef)
	if err := vm.objHashAfterAppend(objRef, keyRef, cellRef, eOff, count+1); err != nil {
		return err
	}
	if objRef == vm.globalLexicalObj {
		vm.bumpGlobalGen() // shadow-binding creation: see appendPropAt
	}
	return nil
}

// defineOwnProp installs keyRef→v with explicit attribute flags — the low-level seam a future
// Object.defineProperty builds on. An existing property's value box and flags are overwritten in
// place; a new one is appended with the flags. (Honoring a non-configurable property's redefine
// rules is a later refinement; this is the raw installer.)
func (vm *VM) defineOwnProp(objRef, keyRef uint32, v value.Value, flags uint32) error {
	if vm.isPrivateSymRef(keyRef) {
		d := descFields{hasConfig: true, configurable: flags&value.PropConfigurable != 0}
		if flags&value.PropAccessor != 0 {
			acc := uint32(v.Payload)
			d.hasGet, d.getter, d.hasSet, d.setter = true, vm.accessorGetter(acc), true, vm.accessorSetter(acc)
		} else {
			d.hasValue, d.value, d.hasWritable, d.writable = true, v, true, flags&value.PropWritable != 0
		}
		return vm.privateSymDefineOrThrow(objRef, keyRef, d)
	}
	if vm.taGetterKey(keyRef) {
		vm.noteTALength(objRef)
	}
	fCell, fOff, oldFlags, found := vm.ownEntry(objRef, keyRef) // hash-indexed objects (the global!) probe O(1)
	if found {
		// Write through a shared slot's box (a redefined global keeps the box the global box cache
		// may hold — the pre-inline "defineOwnProp reuses the box" invariant); an
		// ACCESSOR entry's raw value is an accessor-cell handle, not a box, so overwrite it, with a
		// fresh shared slot when a scope object's accessor becomes data (a lazy global read once).
		if oldFlags&value.PropAccessor != 0 {
			if flags&value.PropAccessor == 0 {
				var err error
				if v, err = vm.scopeSlot(objRef, v); err != nil {
					return err
				}
			}
			vm.writeCellValue(fCell, fOff+value.PropValueOff, v)
		} else {
			vm.setEntryValue(objRef, fCell, fOff, v)
		}
		vm.writeU32(fCell, fOff+value.PropFlagsOff, flags)
		vm.heap.ShapeReattr(objRef, fCell, fOff)
		vm.notePromiseObject(objRef)
		if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched != 0 {
			vm.noteArrayChainKey(objRef, keyRef) // an accessor made data, or new attributes
		}
		if flags != oldFlags && (objRef == vm.globalObj || objRef == vm.globalLexicalObj || vm.watchedForGlobals(objRef)) {
			// A repurpose (data↔accessor, writable flip — incl. the const-init flip on the lexical
			// record) changes what a cached free-global box hit would mean — invalidate. A pure
			// value overwrite (setGlobalRef's every-write path passes identical flags) keeps the
			// cache: the box carries the new value.
			vm.bumpGlobalGen()
		}
		return nil
	}
	if !vm.isExtensible(objRef) {
		return vm.throwType("Cannot define property " + vm.mem.ReadString(keyRef) + ", object is not extensible")
	}
	return vm.appendProp(objRef, keyRef, v, flags)
}

// enumMaxProxyLinks bounds the number of PROXY levels one for-in [[Prototype]] walk may traverse. A raw
// proto chain cannot cycle (ordinarySetProto rejects it), but a getPrototypeOf TRAP can hand back a link
// that closes one, and the spec's EnumerateObjectProperties recurses once per level — node and bun both
// answer a cyclic proxy chain with `RangeError: Maximum call stack size exceeded`. Every cycle must run
// through at least one proxy link (that is the only link a trap can forge), so counting proxy levels
// alone still bounds the walk.
//
// It must count proxy levels ALONE: a proxy-free chain (e.g. 12000 Object.create links) is legal and
// finite, and bounding total depth would throw RangeError on programs the guard has no business seeing.
const enumMaxProxyLinks = 10000

// ekey is one for-in key while enumKeys collects them: an interned name ref, or (ref 0) an index.
type ekey struct {
	ref uint32 // interned name ref; 0 = an index key
	idx uint32
}

// sortEnumLevel puts one level's keys in OrdinaryOwnPropertyKeys order: indices ascending first, then
// names in their (insertion) order.
func sortEnumLevel(level []ekey) {
	sort.SliceStable(level, func(a, b int) bool {
		ka, kb := level[a], level[b]
		if (ka.ref == 0) != (kb.ref == 0) {
			return ka.ref == 0
		}
		return ka.ref == 0 && ka.idx < kb.idx
	})
}

// enumSeenLinear is how many considered keys enumKeys dedups by linear search before it spills them
// into a map.
const enumSeenLinear = 32

// enumKeys builds the for-in key set of v: a fresh array of its enumerable string property
// names, walking own properties then the prototype chain. A name already seen at a more-derived
// level shadows later ones — even when the shadowing property is non-enumerable — so each name
// is emitted at most once and only if its first (most-derived) definition is enumerable. A
// non-object yields an empty array. (Array index keys enumerate as "0".."n-1".) The transient Go maps/slices are computation scratch, not retained VM state.
func (vm *VM) enumKeys(v value.Value) (value.Value, error) {
	// EnumerateObjectProperties consults [[GetOwnProperty]] per key to decide enumerability, and a
	// Module Namespace's is defined via [[Get]] — so for-in over a namespace with an uninitialized
	// export throws ReferenceError rather than yielding keys.
	if v.IsObjectLike() {
		if err := vm.nsUninitCheckAll(v.Ref()); err != nil {
			return value.Undefined, err
		}
	}
	// Keys accumulate as a canonical index or an interned name ref — no Go string, map key, or
	// re-intern per key. Ref dedup is sound because entry keys are canonically interned, and the
	// interned cells are exposed directly in the result array (they are ordinary immutable string
	// cells, same as const-pool strings).
	//
	// Dedup is per PROPERTY KEY, and one ref can name two live own entries — a PropPrivate internal
	// slot and an ordinary property (see ownEntry). The entry walk below must skip private entries
	// BEFORE they reach considerRef, or the slot would consume the ref and drop the visible property.
	// Sized for the source's own entries, the whole key set of the common plain-object for-in, so
	// neither list regrows on the way (capped: a huge object just grows as before).
	sizeHint := 8
	if v.IsObjectLike() {
		sizeHint = max(sizeHint, min(int(vm.readU32(v.Ref(), value.ObjCountOff)), enumSeenLinear))
	}
	keys := make([]ekey, 0, sizeHint)
	// seen is every key considered so far, enumerable or not (a non-enumerable one still shadows). A
	// for-in over a small object considers a handful of keys, so it is a flat list searched linearly;
	// past enumSeenLinear it spills into a map once.
	seen := make([]ekey, 0, sizeHint)
	var seenSet map[ekey]struct{}
	markSeen := func(k ekey) bool { // reports whether k was new
		if seenSet != nil {
			if _, dup := seenSet[k]; dup {
				return false
			}
			seenSet[k] = struct{}{}
			return true
		}
		for _, s := range seen {
			if s == k {
				return false
			}
		}
		seen = append(seen, k)
		if len(seen) > enumSeenLinear {
			seenSet = make(map[ekey]struct{}, 2*len(seen))
			for _, s := range seen {
				seenSet[s] = struct{}{}
			}
		}
		return true
	}
	considerIdx := func(idx uint32, enumerable bool) {
		if markSeen(ekey{0, idx}) && enumerable { // marked shadowed even when non-enumerable
			keys = append(keys, ekey{0, idx})
		}
	}
	considerRef := func(ref uint32, enumerable bool) {
		if idx, ok := vm.canonicalIndexKeyRef(ref); ok { // an index-like named entry orders with the indices
			considerIdx(idx, enumerable)
			return
		}
		if markSeen(ekey{ref, 0}) && enumerable {
			keys = append(keys, ekey{ref, 0})
		}
	}
	if v.IsString() {
		// ToObject(string) is a String exotic object whose own enumerable properties are its index
		// keys 0..len-1 ("length" is non-enumerable, and String.prototype adds nothing enumerable),
		// so `for (k in "ab")` visits "0" then "1". Same ToObject step opSpread takes for a string
		// source. Indices are code-unit positions, matching charAt/length.
		for i := range uint32(vm.strUnitLen(v.Ref())) {
			considerIdx(i, true)
		}
	}
	if v.IsObjectLike() {
		// The chain walk is O.[[GetPrototypeOf]](), not the raw proto slot, and a Proxy is an ordinary
		// station on it: its [[OwnPropertyKeys]] answers for its own level and its [[GetPrototypeOf]]
		// (trap, or a forward to the target) continues the walk. Reading the slot stopped the walk dead
		// at a proxy — a Proxy used as a prototype contributed NO keys, and a Proxy source contributed
		// only its own level, silently losing every inherited key.
		defer vm.releaseRoots(vm.holdRoots())
		for o, proxyLinks := v.Ref(), 0; o != 0; {
			levelStart := len(keys) // OrdinaryOwnPropertyKeys order is per-object: index keys ascending first
			t, h, isProxy := vm.proxyParts(o)
			if isProxy {
				proxyLinks++
				if proxyLinks > enumMaxProxyLinks { // only a proxy link can close a cycle — see enumMaxProxyLinks
					return value.Undefined, vm.throwRange("Maximum call stack size exceeded")
				}
				// Only [[OwnPropertyKeys]] runs here. EnumerateObjectProperties calls [[GetOwnProperty]] on
				// each key AT VISIT TIME (forInAlive, see forInVisit), so running the trap up front would
				// freeze enumerability early and emit the traps in the wrong order. The level, which a
				// getPrototypeOf trap may have made, is held by nothing else while that trap runs.
				vm.holdRoots(vm.refValue(o))
				pk, err := vm.proxyOwnKeys(t, h)
				if err != nil {
					return value.Undefined, err
				}
				for _, k := range pk {
					if !k.IsString() {
						continue // for-in is string keys only
					}
					kr, err := vm.propKeyOf(k)
					if err != nil {
						return value.Undefined, err
					}
					considerRef(kr, true) // tentatively enumerable; the visit re-asks [[GetOwnProperty]]
				}
			} else {
				if elems := vm.arrayElements(o); elems != 0 {
					denseEnd := min(vm.readU32(elems, value.ElemLengthOff), vm.readU32(elems, value.ElemCapOff))
					for i := uint32(0); i < denseEnd; i++ {
						if err := vm.poll(); err != nil {
							return value.Undefined, err
						}
						if vm.rawSlot(elems, i).IsMissing() {
							continue // a hole is not an own property key
						}
						considerIdx(i, vm.elemFlags(elems, i)&value.PropEnumerable != 0)
					}
				} else if dict := vm.arrayDict(o); dict != 0 { // a sparse array's index keys, ascending
					for _, idx := range vm.dictSortedKeys(dict) {
						if err := vm.poll(); err != nil {
							return value.Undefined, err
						}
						_, flags, _ := vm.dictGet(dict, idx)
						considerIdx(idx, flags&value.PropEnumerable != 0)
					}
				}
				if ta := vm.typedArrayParts(o); ta != 0 && !vm.taDetached(ta) {
					for i := uint32(0); i < vm.taLength(ta); i++ { // integer-indexed exotic own keys, all enumerable
						if err := vm.poll(); err != nil {
							return value.Undefined, err
						}
						considerIdx(i, true)
					}
				}
				if n, ok := vm.boxedStringUnitLen(o); ok { // String exotic: indexed chars are enumerable own keys
					for i := uint32(0); i < uint32(n); i++ {
						if err := vm.poll(); err != nil {
							return value.Undefined, err
						}
						considerIdx(i, true)
					}
				}
				// The raw proto slot is the next level exactly when o is not a proxy, which this branch is.
				lastLevel := vm.readU32(o, value.ObjProtoOff) == 0
				if !lastLevel {
					// A lazy function's deferred keys are own, non-enumerable, and shadow the levels above.
					vm.forEachDeferredKey(o, func(ref uint32) { considerRef(ref, false) })
				}
				vm.forEachEntry(o, func(cellRef uint32, eOff int, nameRef uint32) bool {
					if vm.isSymbolKey(nameRef) {
						return true // for-in is string keys only
					}
					flags := vm.readU32(cellRef, eOff+value.PropFlagsOff)
					if !isOwnProperty(flags) {
						// A private entry must not even be CONSIDERED: considerRef marks a ref shadowed even
						// when non-enumerable, so a slot would drop the ORDINARY entry (and any inherited
						// one) under the same key. An internal slot is not a property; it shadows nothing.
						return true
					}
					if flags&value.PropEnumerable == 0 && lastLevel {
						// A non-enumerable key at the END of the chain yields nothing and has no level
						// above it to shadow: %Object.prototype%'s methods, on every plain for-in.
						return true
					}
					considerRef(nameRef, flags&value.PropEnumerable != 0)
					return true
				})
				level := keys[levelStart:] // per-level OrdinaryOwnPropertyKeys order: indices ascending, then names in insertion order
				// With no index key at this level the order is already insertion order (the comparator
				// below is false for every pair of named keys), so the stable sort is skipped.
				hasIdx := false
				for _, k := range level {
					if k.ref == 0 {
						hasIdx = true
						break
					}
				}
				if hasIdx {
					sortEnumLevel(level)
				}
				o = vm.readU32(o, value.ObjProtoOff)
				continue
			}
			// A proxy level is NOT re-sorted: [[OwnPropertyKeys]] for a proxy is the trap's list verbatim
			// (the index-first reordering is OrdinaryOwnPropertyKeys, which a trap bypasses).
			proto, perr := vm.getProtoResult(o) // through o: the ownKeys trap may have revoked it
			if perr != nil {
				return value.Undefined, perr
			}
			if !proto.IsObjectLike() {
				break // null (or a trap-returned null): the chain ends here
			}
			o = proto.Ref()
		}
	}
	arr, err := vm.newArray(uint32(len(keys)))
	if err != nil {
		return value.Undefined, err
	}
	elems := vm.arrayElements(arr.Ref())
	for i, k := range keys {
		sv := value.NewString(k.ref)
		if k.ref == 0 {
			if sv, err = vm.AllocString(strconv.FormatUint(uint64(k.idx), 10)); err != nil {
				return value.Undefined, err
			}
		}
		vm.setElemAt(elems, uint32(i), sv)
	}
	return arr, nil
}

// sameValue implements ECMAScript SameValue: strings compare by content; numbers by their raw bits
// (so canonical NaN is SameValue NaN, and +0 is NOT SameValue -0 — distinct bit patterns); every
// other kind (bool/undefined/null and object/function identity) by the raw value compare. Used by
// the property-redefine validation to decide whether a descriptor's value/get/set actually changes.
func (vm *VM) sameValue(a, b value.Value) bool {
	if a.IsString() || b.IsString() {
		return a.IsString() && b.IsString() && vm.sameStringContent(a.Ref(), b.Ref())
	}
	if a.IsBigInt() || b.IsBigInt() { // BigInts compare by mathematical value, not cell identity
		return a.IsBigInt() && b.IsBigInt() && vm.bigIntOf(a).Cmp(vm.bigIntOf(b)) == 0
	}
	if a.IsNumber() && b.IsNumber() {
		// Defence in depth for the Smi representation: the raw two-word compare below says
		// Smi(1) != Number(1.0), and SameValue must not depend on which representation a number
		// arrived in. elemAt canonicalizes at the array boundary so this should not be reachable
		// from there, but SameValue is the one comparison whose wrongness is silent.
		x, y := a.Number(), b.Number()
		if x != x || y != y {
			return x != x && y != y // NaN is SameValue to itself, to nothing else
		}
		if x == 0 && y == 0 {
			return math.Signbit(x) == math.Signbit(y) // +0 is NOT SameValue to -0
		}
		return x == y
	}
	return a == b
}

// SameValue is the exported ECMAScript SameValue (strings by content, BigInts by value, numbers by
// bit pattern so NaN≡NaN and +0≢−0, everything else by identity) — used by the test262 harness.
func (vm *VM) SameValue(a, b value.Value) bool { return vm.sameValue(a, b) }

// getOwnProp returns the value and attribute flags of an OWN property keyRef (no prototype walk), and
// whether it exists — the read behind Object.getOwnPropertyDescriptor and the writable check on
// assignment, through the object's property index when it has one (ownEntryOf). It steps over
// PropPrivate entries: an internal slot (or a class `#x`) has no property key, so [[GetOwnProperty]]
// must report the key as absent. Without the skip, defineOwnDesc read the SLOT's flags as the
// "current" descriptor and carried PropPrivate into the property it then appended —
// Object.defineProperty(weakRef, " WeakRefTarget", …) reported success while creating an invisible
// entry.
func (vm *VM) getOwnProp(objRef, keyRef uint32) (v value.Value, flags uint32, found bool) {
	cellRef, eOff, flags, found := vm.ownEntryOf(objRef, keyRef, value.PropPrivate)
	switch {
	case !found:
		return value.Value{}, 0, false
	case flags&value.PropAccessor != 0:
		return value.Value{Kind: 0, Payload: uint64(vm.entryPayload(cellRef, eOff))}, flags, true // accessor-cell handle (callers gate on flags)
	}
	return vm.entryValue(cellRef, eOff), flags, true
}

// appendSlot locates (allocating extension blocks as needed) entry slot idx (heap.Heap.AppendSlot).
func (vm *VM) appendSlot(objRef, idx uint32) (cellRef uint32, eOff int, err error) {
	return vm.heap.AppendSlot(objRef, idx)
}

// deleteProp removes the own property keyRef from the object at objRef and reports success.
// With no property descriptors every property is configurable, so deletion always succeeds:
// an existing property is removed, and deleting an absent property is a no-op that still
// "succeeds" (JS `delete o.missing` is true). Removal shifts every later entry down one slot so
// insertion order is PRESERVED (JS [[OwnPropertyKeys]] keeps the relative order of the survivors),
// clears the freed tail slot, and decrements the count; the orphaned value box becomes collectable.
// compactEntries rewrites an object's live entries densely (heap.Heap.CompactEntries).
func (vm *VM) compactEntries(objRef uint32) { vm.heap.CompactEntries(objRef) }

func (vm *VM) deleteProp(objRef, keyRef uint32) bool {
	if vm.taGetterKey(keyRef) {
		vm.noteTALength(objRef)
	}
	// TypedArray Integer-Indexed [[Delete]]: a valid in-bounds index cannot be deleted (false); a
	// canonical-numeric key that is out of bounds / not a valid index "deletes" successfully (true).
	if ta := vm.typedArrayParts(objRef); ta != 0 && !vm.isSymbolKey(keyRef) {
		name := vm.keyIndexName(keyRef)
		if idx, ok := canonicalIndexString(name); ok {
			return vm.taDetached(ta) || idx >= vm.taLength(ta)
		}
		if _, ok := canonicalNumericIndex(name); ok {
			return true // a numeric non-index ("-0","1.5","NaN","1e21",negative) is never a valid index
		}
	}
	// String exotic [[Delete]]: "length" and every in-range index char are non-configurable own
	// properties, so they cannot be deleted; an out-of-range index is not own and "deletes" trivially.
	if n, ok := vm.boxedStringUnitLen(objRef); ok && !vm.isSymbolKey(keyRef) {
		name := vm.keyIndexName(keyRef)
		if name == "length" {
			return false
		}
		if idx, ok := canonicalIndexString(name); ok && int(idx) < n {
			return false
		}
	}
	// A dense array element: [[Delete]] turns the slot into a hole (a non-configurable promoted slot
	// cannot be deleted). The entry walk below only sees named properties, never the dense vector.
	if !vm.isSymbolKey(keyRef) {
		if cell, isDict := vm.arrayInternal(objRef); cell != 0 {
			if vm.keyIndexView(keyRef) == "length" {
				return false // an array's "length" is a non-configurable own property — never deletable
			}
			if isDict {
				if idx, ok := canonicalIndexString(vm.keyIndexView(keyRef)); ok {
					if _, flags, found := vm.dictGet(cell, idx); found {
						if flags&value.PropConfigurable == 0 {
							return false // a non-configurable index can't be deleted
						}
						vm.dictDelete(cell, idx)
						return true
					}
					return true // an absent index deletes vacuously (no own property there)
				}
				// a non-index key on a dict array: a named property — fall through to the entry walk.
			} else {
				elems := cell
				// Only an index within the dense capacity is a real dense slot; an index in the sparse tail
				// [cap, length) is a hole or a named entry — rawSlot/setElemAt there would read/write out of
				// bounds, so let it fall through to the entry walk below.
				if idx, ok := canonicalIndexString(vm.keyIndexView(keyRef)); ok && idx < vm.readU32(elems, value.ElemCapOff) {
					if vm.densePresent(elems, idx) {
						if vm.elemFlags(elems, idx)&value.PropConfigurable == 0 {
							return false
						}
						vm.setElemAt(elems, idx, value.Hole)
						return true
					}
					// A Missing in-cap slot is usually a plain hole, but an index converted to a
					// defineProperty accessor lives as a NAMED entry with a holed dense slot — fall through
					// to the entry walk (it removes the entry, or returns true for a genuine absent hole).
				}
			}
		}
	}
	if keyRef == vm.lengthKeyRef() || keyRef == vm.nameKeyRef() {
		// A deferred tail is placed right behind the length and name it was born after, so it is
		// built while both still stand.
		vm.maybeMaterializeFuncTail(objRef)
	}
	tCell, tOff, targetFlags, found := vm.ownEntry(objRef, keyRef)
	if !found {
		return true // deleting an absent own property succeeds
	}
	if targetFlags&value.PropConfigurable == 0 {
		return false // a non-configurable property cannot be deleted
	}
	if objRef == vm.globalObj || objRef == vm.globalLexicalObj || vm.watchedForGlobals(objRef) {
		vm.bumpGlobalGen() // the entry (and its box) dies: guard-kill every cached free-global box
	}
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched != 0 { // every protocol's objects are watched
		if vm.forOfArrayWatched(objRef) {
			// ANY delete on these two objects — not just of @@iterator/.next themselves — can move the
			// for-of fast-path probe addresses: the tombstone/shift below can relocate a LATER entry into
			// the watched slot, and a hash-indexed delete may trigger compactEntries, which rewrites
			// EVERY surviving entry's position densely. See value.ObjForOfProtoPatched.
			vm.markForOfProtoPatched()
		}
		if vm.forOfMapWatched(objRef) {
			vm.markForOfMapProtoPatched() // the same, for the Map protocol's two objects
		}
		if vm.forOfSetWatched(objRef) {
			vm.markForOfSetProtoPatched() // and the Set protocol's
		}
		if vm.forOfIterSelfWatched(objRef) {
			vm.markIterSelfPatched() // and what a collection iterator's GetIterator reads
		}
		vm.noteArrayChainKey(objRef, keyRef)
	}
	vm.notePromiseObject(objRef)
	vm.heap.RemoveEntry(objRef, tCell, tOff, targetFlags)
	// Mapped Arguments [[Delete]]: removing a mapped index breaks its alias to the parameter binding
	// (the shared box survives on the parameter; the index is gone). Drop it from the [[ParameterMap]].
	// An object with no internal cell is no Arguments object: its key's text is not read.
	if vm.objInternal(objRef) != 0 && !vm.isSymbolKey(keyRef) {
		if idx, ok := canonicalIndexString(vm.keyIndexView(keyRef)); ok {
			vm.argUnmap(objRef, idx)
		}
	}
	return true
}

// markGeneratorFrame marks a suspended generator/async frame's parked register window (its roots):
// every live register, the bound `this`, and — for a super-aware frame — the function object and
// new.target; and its own handler stack. genCell is a TagGenerator internal cell.
func (vm *VM) markGeneratorFrame(genCell uint32) {
	vm.tracer.Mark(mem.Ref(vm.readU32(genCell, value.GenHandlersOff)))
	fr := vm.readU32(genCell, value.GenFrameOff)
	if fr == 0 {
		return
	}
	vm.tracer.Mark(fr)
	if vm.tracer.Stepping() && vm.driven(genCell) {
		// An incremental mark's step, under a frame that runs: its slots may be stale and change without
		// the barrier. When the driving ends popGenRoot remembers the generator, and a final pause that
		// finds it still driven walks it from genRoots.
		return
	}
	fn := vm.protoRef(vm.readU32(genCell, value.GenFuncOff)) // GenFuncOff is a packed (module, index) ref
	frame := mem.Ref(fr)
	// A generator whose ENTRY SEGMENT is running lowered (runEntryLowered drives the native or emulator
	// tier against this HEAP frame) has stale slot KIND lanes, so the getReg walk below would FORGE refs
	// (a live f64 payload under a stale KindObject lane). The exit map must be applied instead, and only
	// this walk can: markRoots applies lowered maps inside mem.WalkFrames, which never visits a heap
	// TagFrame. Reachable because a destructuring parameter pattern compiles an IteratorClose region whose
	// calls are service exits, so a collection can park the frame before OpGenStart's canonical spill.
	//
	// Unless the entry is running a deopted continuation (a caught throw's catch/finally block, on the
	// bytecode tier): the registry may still name the frame (deoptFrame's comment), and markRoots
	// gives a deopt frame the uniform walk below for the same reason, which this walk must match.
	if _, deopt := vm.deoptSlots(frame); !deopt && vm.gcLowered != nil {
		if lf, ok := vm.gcLowered.Frames[fr]; ok {
			vm.markLoweredFrame(frame, lf)
			return
		}
	}
	for r := uint16(0); r < fn.NumRegs; r++ {
		vm.markReachable(vm.getReg(frame, r))
	}
	vm.markReachable(vm.readThis(frame, fn.NumRegs))
	// The running function (NumRegs+2), which every frame keeps. Nothing else reaches a generator's
	// function object: the generator cell holds GenFuncOff, a packed (module, index) FuncProto ref, not
	// the OBJECT, and a generator function's .prototype carries no .constructor back-pointer (func.go),
	// so once the enclosing frame is popped the parked slot is the only reference. hostLegacyCaller and
	// a stack trace read a frame's funcObj and only check IsFunction(), so a swept-and-reused cell would
	// yield a wild function value.
	vm.markReachable(vm.readFuncObj(frame, fn.NumRegs))
	// new.target (+3), gated on the SAME predicate that allocated it (hasNewTargetSlot), and marked only
	// where something WRITES it: suspendFrame writes Undefined there for UsesSuper/UsesNewTarget (a
	// generator/async fn is never `new`-invoked), and a lowered entry never does. This keeps the walk
	// correct if a suspendable ever carries a real new.target.
	if hasNewTargetSlot(fn) && (fn.UsesSuper || fn.UsesNewTarget) {
		vm.markReachable(vm.readNewTarget(frame, fn.NumRegs))
	}
	// The lexEnv / varEnv metadata slots (NumRegs+4 / +5), for an env-participating generator. A STACK
	// frame gets these from mem.WalkFrames (frameSlots(callee) = NumRegs+6), but this walk is by hand: the
	// block/with records a generator pushed are CHILDREN of the captured env (parent pointers run the
	// other way), and the function env is referenced only from these two slots.
	if hasEnvSlots(fn) {
		vm.markReachable(vm.readLexEnv(frame, fn.NumRegs))
		vm.markReachable(vm.readVarEnv(frame, fn.NumRegs))
	}
}

// typeError builds the value thrown for a TypeError.
func (vm *VM) typeError(msg string) (value.Value, error) { return vm.newError("TypeError", msg) }

// opGetProp executes OpGetProp: R[a] = R[b][Strings[c]]. The property name is a constant, so its
// canonical interned ref comes straight from the const pool (propKeyRef) — no table scan — and the
// whole read (nullish TypeError, primitive wrapper, array length/index, object by-ref lookup) is
// the shared getMemberValue, the same path the lowered tiers' SvcGetMember uses.
func (vm *VM) opGetProp(frame mem.Ref, a, b, c uint16) error {
	keyRef, ok := vm.propKeyRef(c)
	if !ok {
		return badNameIndex(c)
	}
	recv := vm.getReg(frame, b)
	// Per-name inline cache: the module's IC cell holds an entry per name-const (value.ICEntrySize:
	// its index word and its ways); the name+flags guard re-validates on every probe, so a
	// cold/stale/wrong-object entry cleanly misses. Only PLAIN objects (no internal-data cell) are
	// probed: an exotic receiver's special keys (a boxed String's length/indices, an array's
	// length, a proxy's traps) take priority over entry-chain lookups — e.g. a sloppy write to a
	// boxed String's length leaves a shadowed junk entry the exotic read must win over — so those
	// keep the full path. A data-property hit is one box read; an accessor hit routes to
	// getMemberValue so its getter runs. On a complete own MISS the proto words cache the
	// receiver's immediate prototype's direct-block slot — the class-method dispatch shape —
	// validated live (icProbeProto), so no proto walk on the steady state.
	if recv.IsObjectLike() && vm.icRef != 0 && vm.objInternal(recv.Ref()) == 0 {
		objRef := recv.Ref()
		icOff := int(c) * value.ICEntrySize
		if eOff, ok := vm.directEntryOff(objRef, vm.readU32(vm.icRef, icOff+value.ICIndexOff)); ok && vm.readU32(objRef, eOff+value.PropNameOff) == keyRef {
			if vm.readU32(objRef, eOff+value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted) == 0 {
				// A Missing here is an UNINITIALIZED binding read through a scope object or a module
				// namespace, never an ordinary value: fall to the full path, which classifies it and
				// throws. Testing the loaded value costs one kind compare and no memory read.
				if v := vm.entryValue(objRef, eOff); !v.IsMissing() {
					vm.setReg(frame, a, v) // inline value (or through a scope object's shared box)
					return nil
				}
			}
			// Falling out of here means either an accessor/tombstone flag, or an uninitialized
			// binding: the full path resolves both. Own-precedence: it must also SUPPRESS the proto
			// probe (an own accessor outranks a cached proto data slot — its getter must run).
		} else {
			switch v, state := vm.icScanDirect(objRef, keyRef, icOff); state {
			case icHit:
				vm.setReg(frame, a, v)
				return nil
			case icAbsent:
				// No entry named keyRef in the direct block. If the scan was also COMPLETE (the entry
				// cursor never passed the direct block), the key is truly own-absent and the immediate
				// prototype's cached slot may resolve it.
				count, _ := vm.objCountAndExtensible(objRef)
				if int(count) <= vm.directCap(objRef) {
					if v, ok := vm.icProbeProto(objRef, keyRef, icOff); ok {
						vm.setReg(frame, a, v)
						return nil
					}
				}
			case icFoundNotData:
				// accessor/tombstone under a foreign ownIdx: full path, and no proto probe.
			}
		}
	}
	v, err := vm.getMemberValue(recv, keyRef)
	if err != nil {
		return err
	}
	vm.setReg(frame, a, v)
	return nil
}

// icScanDirect scan states: a plain-data hit (cached + returned), a name match that is not plain
// data (accessor or tombstone — the full path must resolve it AND own-precedence forbids the proto
// probe), or no entry named keyRef in the direct block at all (proto probing is allowed if the
// scan was also complete — the caller's count gate).
const (
	icAbsent = iota
	icHit
	icFoundNotData
)

// icScanDirect is the per-name IC's own recache path: scan objRef's DIRECT entry block for keyRef; a
// plain data-property find stores its index (below the cell's capacity, which the probes check
// against the cell's size) and returns the value. An accessor
// or tombstone match reports icFoundNotData; an absent name reports icAbsent. Either non-hit takes
// the full path, so the cache only ever holds direct-block data hits — mirroring the lowered tier's
// clampDirect scan. icOff is the name-const's byte offset into the IC cell (constIdx*ICNameEntrySize).
func (vm *VM) icScanDirect(objRef, keyRef uint32, icOff int) (value.Value, int) {
	count, _ := vm.objCountAndExtensible(objRef)
	n := min(int(count), vm.directCap(objRef))
	for i := 0; i < n; i++ {
		eOff := value.ObjEntriesOff + i*value.PropEntrySize
		if vm.readU32(objRef, eOff+value.PropNameOff) != keyRef {
			continue
		}
		if vm.readU32(objRef, eOff+value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted) != 0 {
			return value.Undefined, icFoundNotData // accessor (getter must run) or tombstone: the full path resolves
		}
		v := vm.entryValue(objRef, eOff)
		if v.IsMissing() {
			return value.Undefined, icFoundNotData // uninitialized binding: the full path throws
		}
		vm.writeU32(vm.icRef, icOff+value.ICIndexOff, uint32(i))
		return v, icHit
	}
	return value.Undefined, icAbsent
}

// icProbeProto resolves a complete own-miss against the receiver's IMMEDIATE prototype through the
// per-name entry's way keyed by that prototype (value.ICLoadProtoByProto) — the class-method dispatch
// shape (instance → C.prototype.m). The way's key is an identity token, never dereferenced: it must
// equal the receiver's LIVE proto ref, so every read below is on the live proto object, and the
// name+flags recheck at the way's index validates the entry (staleness from delete-shift/compaction
// degrades to a miss). Only a PLAIN proto is served (objInternal==0, checked live — exotic own keys
// and proxy traps outrank entries), and only a plain-data direct-block slot is ever cached, mirroring
// the own cache's discipline. A probe miss rescans the proto's direct block once (icScanProto) to
// recache; anything else falls to the full path — which also covers depth≥2 hits (e.g.
// Object.prototype), deliberately left uncached.
func (vm *VM) icProbeProto(objRef, keyRef uint32, icOff int) (value.Value, bool) {
	p := vm.readU32(objRef, value.ObjProtoOff)
	if p == 0 || vm.objInternal(p) != 0 {
		return value.Undefined, false
	}
	if h, ok := vm.icWay(vm.icRef, icOff, p); ok && h>>value.ICKindShift == value.ICLoadProtoByProto {
		if v, ok := vm.icProtoEntry(p, keyRef, h&value.ICHandlerIndex); ok {
			return v, true
		}
	}
	return vm.icScanProto(p, keyRef, icOff)
}

// icProtoEntry reads the prototype p's entry at index idx when it is still keyRef's plain-data
// direct-block entry. Any mismatch is a clean miss (returns !ok) — the caller rescans.
func (vm *VM) icProtoEntry(p, keyRef, idx uint32) (value.Value, bool) {
	if eOff, ok := vm.directEntryOff(p, idx); ok {
		if vm.readU32(p, eOff+value.PropNameOff) == keyRef &&
			vm.readU32(p, eOff+value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted) == 0 {
			// A Missing is an UNINITIALIZED binding seen through the PROTOTYPE — Object.create(ns).x
			// where ns is a Module Namespace — never an ordinary value: fall to the full path, which
			// classifies it and throws, exactly as the own-entry cache does (icScanDirect).
			if v := vm.entryValue(p, eOff); !v.IsMissing() {
				return v, true
			}
		}
	}
	return value.Undefined, false
}

// icScanProto is the proto way's recache path: scan the (live, plain) proto's DIRECT entry block
// for keyRef; a plain data-property find fills a way keyed by p (icFill) and returns the value. An
// accessor, tombstone, or absent name reports !ok — the full path resolves (getter with the right
// receiver, grand-proto walk, …) and nothing is cached.
func (vm *VM) icScanProto(p, keyRef uint32, icOff int) (value.Value, bool) {
	count, _ := vm.objCountAndExtensible(p)
	n := min(int(count), vm.directCap(p))
	for i := 0; i < n; i++ {
		eOff := value.ObjEntriesOff + i*value.PropEntrySize
		if vm.readU32(p, eOff+value.PropNameOff) != keyRef {
			continue
		}
		if vm.readU32(p, eOff+value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted) != 0 {
			return value.Undefined, false
		}
		v := vm.entryValue(p, eOff)
		if v.IsMissing() {
			return value.Undefined, false // uninitialized binding on the proto: the full path throws
		}
		vm.icFill(vm.icRef, icOff, p, uint32(i)|value.ICLoadProtoByProto<<value.ICKindShift, 0)
		return v, true
	}
	return value.Undefined, false
}

// getMemberValue reads the property named by the interned heap string nameRef off any receiver
// value — the dynamic read behind the SvcGetMember value-service (the lowered tiers' fallback for a
// property access on an rtVal): a nullish receiver is a TypeError, a primitive reads through its
// wrapper, an object reads its (own + inherited) members. A plain object looks the property up by
// nameRef directly (getProp's ref-equality): nameRef is the lowering's OpStrConst ref — and since
// const strings are interned through the same table, that IS the canonical interned ref a lowered
// object stored as its entry name, so they match. An array's length/index keys, and a primitive's
// wrapper members, are by content, so those read the string out.
func (vm *VM) getMemberValue(recv value.Value, nameRef uint32) (value.Value, error) {
	if recv == value.Null || recv == value.Undefined {
		return value.Undefined, vm.nullishNameError(recv, vm.mem.ReadString(nameRef), false)
	}
	if !recv.IsObjectLike() {
		return vm.primitiveMemberRef(recv, nameRef)
	}
	objRef := recv.Ref()
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxyGet(t, h, nameRef, recv)
	}
	if cell, isDict := vm.arrayInternal(objRef); cell != 0 { // an array (dense or sparse): length/index are content-keyed
		// Fast path for `.length` — the hot array read (a loop bound reads it every iteration): a cached
		// ref compare instead of ReadString + getMember's string re-check. Matches getMember's "length" arm.
		if vm.lengthKey == 0 {
			vm.lengthKey, _ = vm.internPropKey("length")
		}
		if nameRef == vm.lengthKey {
			return value.Number(float64(vm.readU32(cell, value.ElemLengthOff))), nil
		}
		// The index arm, by ref — mirrors getMember's array arm without materializing the name; a named
		// non-index (a method read like arr.push) goes straight to readMember by ref.
		if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok {
			if isDict {
				if v, _, found := vm.dictGet(cell, idx); found {
					return v, nil // a sparse dictionary data entry
				}
				if idx >= vm.readU32(cell, value.ADLengthOff) && !vm.protoChainIndexed(objRef) {
					return value.Undefined, nil // past length, no inherited index
				}
			} else if idx >= vm.readU32(cell, value.ElemLengthOff) {
				if !vm.protoChainIndexed(objRef) {
					return value.Undefined, nil // past length, no inherited index possible
				}
			} else if idx < vm.readU32(cell, value.ElemCapOff) {
				if !vm.rawSlot(cell, idx).IsMissing() {
					return vm.elemAt(cell, idx), nil // dense region, present slot
				}
				if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjHasIndexedEntry == 0 && !vm.protoChainIndexed(objRef) {
					return value.Undefined, nil // a hole, with no indexed property on the array or its chain
				}
			}
			// An evicted accessor / sparse tail / inherited index: readMember resolves it below.
		}
	}
	return vm.readMember(recv, objRef, nameRef) // own + inherited; invokes a getter with this = recv
}

// getMemberRef is getMember with the key already interned — the host-side read for the hot
// iterator-protocol keys (done/value/next), skipping the per-call intern probe.
func (vm *VM) getMemberRef(objRef, keyRef uint32) (value.Value, error) {
	return vm.getMemberValue(vm.refValue(objRef), keyRef)
}

// doneKeyRef / valueKeyRef / nextKeyRef return the cached interned refs of the iterator-protocol
// keys, interning on first use (the vm.lengthKey pattern).
func (vm *VM) doneKeyRef() uint32 {
	if vm.doneKey == 0 {
		vm.doneKey, _ = vm.internPropKey("done")
	}
	return vm.doneKey
}

func (vm *VM) valueKeyRef() uint32 {
	if vm.valueKey == 0 {
		vm.valueKey, _ = vm.internPropKey("value")
	}
	return vm.valueKey
}

func (vm *VM) nextKeyRef() uint32 {
	if vm.nextKey == 0 {
		vm.nextKey, _ = vm.internPropKey("next")
	}
	return vm.nextKey
}

func (vm *VM) returnKeyRef() uint32 {
	if vm.returnKey == 0 {
		vm.returnKey, _ = vm.internPropKey("return")
	}
	return vm.returnKey
}

// lengthKeyRef / nameKeyRef / protoKeyRef / ctorKeyRef are the function-meta keys, cached the same
// way: every function creation defines .length/.name (+ .prototype/.constructor when constructible)
// and every `new` reads .prototype, so re-interning these per creation would cost a hash probe + strcmp
// per call inside newFunction.
func (vm *VM) lengthKeyRef() uint32 {
	if vm.lengthKey == 0 {
		vm.lengthKey, _ = vm.internPropKey("length")
	}
	return vm.lengthKey
}

func (vm *VM) nameKeyRef() uint32 {
	if vm.nameKey == 0 {
		vm.nameKey, _ = vm.internPropKey("name")
	}
	return vm.nameKey
}

func (vm *VM) protoKeyRef() uint32 {
	if vm.protoKey == 0 {
		vm.protoKey, _ = vm.internPropKey("prototype")
	}
	return vm.protoKey
}

func (vm *VM) ctorKeyRef() uint32 {
	if vm.ctorKey == 0 {
		vm.ctorKey, _ = vm.internPropKey("constructor")
	}
	return vm.ctorKey
}

// primitiveMember reads property `name` off a non-nullish primitive via its wrapper prototype.
// Strings additionally expose the exotics .length (UTF-16 code-unit count) and canonical-index
// character access; numbers and booleans resolve only inherited members. A primitive whose
// wrapper isn't installed (a minimal VM) reads undefined — JS would throw on a nullish base, but
// the nullish case is handled by the callers, so here we stay lenient.
func (vm *VM) primitiveMember(v value.Value, name string) (value.Value, error) {
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return vm.primitiveMemberRef(v, keyRef)
}

// primitiveMemberRef is primitiveMember by interned ref: it avoids ReadString + a re-intern on the hot
// getMemberValue path, and — crucially — decodes the string's UTF-16 code units ONLY when the key is
// actually "length" or a canonical index. A method read like "abc".toUpperCase (the common case) skips
// the decode (and its []uint16 allocation) entirely and goes straight to the wrapper prototype.
func (vm *VM) primitiveMemberRef(v value.Value, nameRef uint32) (value.Value, error) {
	if v.IsString() {
		if vm.lengthKey == 0 {
			vm.lengthKey, _ = vm.internPropKey("length")
		}
		if nameRef == vm.lengthKey {
			return value.Number(float64(vm.strUnitLen(v.Ref()))), nil
		}
		if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok {
			u, inRange, err := arenastr.UnitAt(vm.mem, v.Ref(), int(idx))
			if err != nil {
				return value.Undefined, err
			}
			if inRange {
				ch, err := arenastr.FromUnit(vm.mem, u)
				return value.NewString(ch), err
			}
			// Past the end the string has no own property (10.4.3.5 StringGetOwnProperty answers
			// undefined), so [[Get]] continues to String.prototype like any other key.
		}
	}
	proto := vm.primitiveProto(v)
	if proto == 0 {
		return value.Undefined, nil
	}
	return vm.readMember(v, proto, nameRef) // a getter on the wrapper prototype runs with this = v
}

// primitiveProto returns the wrapper prototype a primitive's inherited members resolve through
// (String/Number/Boolean/Symbol/BigInt.prototype), or 0 when the wrapper isn't installed.
func (vm *VM) primitiveProto(v value.Value) uint32 {
	switch {
	case v.IsString():
		return vm.stringProto
	case v.IsNumber():
		return vm.numberProto
	case v.IsBool():
		return vm.boolProto
	case v.IsSymbol():
		return vm.symbolProto
	case v.IsBigInt():
		return vm.bigintProto
	}
	return 0
}

// getMember reads property `name` with array awareness: on an array it resolves "length" to the
// element count and a canonical-index name to that element (undefined past the end); otherwise
// (and for any plain object) it reads the named property. The opGetProp/opGetIndex handlers and
// the host harness all go through it so array index/length semantics live in one place.
func (vm *VM) getMember(objRef uint32, name string) (value.Value, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		keyRef, err := vm.internPropKey(name)
		if err != nil {
			return value.Undefined, err
		}
		return vm.proxyGet(t, h, keyRef, vm.refValue(objRef))
	}
	if cell, isDict := vm.arrayInternal(objRef); cell != 0 {
		if name == "length" {
			return value.Number(float64(vm.readU32(cell, value.ElemLengthOff))), nil
		}
		if idx, ok := canonicalIndexString(name); ok {
			if isDict {
				if v, _, found := vm.dictGet(cell, idx); found {
					return v, nil // a sparse dictionary data entry
				}
				if idx >= vm.readU32(cell, value.ADLengthOff) && !vm.protoChainIndexed(objRef) {
					return value.Undefined, nil // past length, no inherited index
				}
				// a hole, or a named accessor at this index, or an inherited index — resolve via readMember.
			} else if idx >= vm.readU32(cell, value.ElemLengthOff) {
				if !vm.protoChainIndexed(objRef) {
					return value.Undefined, nil // past length, no inherited index possible
				}
				// past length, but the prototype chain carries an index (e.g. Array.prototype[i]) —
				// [[Get]] resolves it via readMember below.
			} else if idx < vm.readU32(cell, value.ElemCapOff) && !vm.rawSlot(cell, idx).IsMissing() {
				return vm.elemAt(cell, idx), nil // dense region, present slot
			}
			// A hole within cap (possibly an evicted accessor), or the sparse tail [cap, length): fall
			// through to the named-property read (readMember resolves an accessor / the prototype chain).
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		if idx, ok := canonicalIndexString(name); ok {
			if !vm.taDetached(ta) && idx < vm.taLength(ta) {
				return vm.typedArrayGet(ta, idx)
			}
			return value.Undefined, nil // out of bounds: undefined, never the prototype
		}
		if _, ok := canonicalNumericIndex(name); ok {
			return value.Undefined, nil // a numeric non-index ("-0","1.5","NaN",…): undefined, never named/proto
		}
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return vm.readMember(vm.refValue(objRef), objRef, keyRef)
}

// setMember writes v to property `name` with array awareness: on an array, a canonical-index
// name stores the element (growing the dense vector), and writing "length" is deferred; any
// other name is an ordinary property write.
func (vm *VM) setMember(objRef uint32, name string, v value.Value) error {
	_, err := vm.setMemberResult(objRef, name, v)
	return err
}

// setMemberResult is setMember reporting [[Set]] success (for strict-mode throw-on-failure).
func (vm *VM) setMemberResult(objRef uint32, name string, v value.Value) (bool, error) {
	if handled, ok, err := vm.setExoticKey(objRef, name, v); handled {
		return ok, err
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return false, err
	}
	return vm.setPropResult(objRef, keyRef, v)
}

// setExoticKey is the part of [[Set]](O, P, V, O) that a STRING key answers before any property entry
// is consulted, because O is an exotic object whose keys of that shape are not entries at all:
//
//	array         "length" and canonical index strings (the element store);
//	typed array   every CanonicalNumericIndexString — a valid index stores, anything else ("Infinity",
//	              "NaN", "-0", "1.5", "-1", an index past the length or on a detached buffer) converts
//	              V (valueOf runs) and then does nothing, and the set succeeds;
//	String box    "length" and an in-bounds index are non-writable (the set fails).
//
// handled=false means the key is an ordinary property of O and the caller continues with the entry
// chain (setPropResult). It is the one copy of these arms for both [[Set]] entries, setMemberResult
// (Go-string key) and setMemberRefResult (interned key).
func (vm *VM) setExoticKey(objRef uint32, name string, v value.Value) (handled, ok bool, err error) {
	if cell, isDict := vm.arrayInternal(objRef); cell != 0 {
		if name == "length" {
			ok, err = vm.setArrayLength(objRef, cell, v)
			return true, ok, err
		}
		if idx, isIdx := canonicalIndexString(name); isIdx {
			ok, err = vm.arraySetIndexAny(objRef, cell, isDict, idx, v)
			return true, ok, err
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		if idx, isIdx := canonicalIndexString(name); isIdx {
			if err := vm.typedArraySet(ta, idx, v); err != nil {
				return true, false, err
			}
			return true, !vm.taImmutableIndex(ta, idx), nil
		}
		if _, isNum := canonicalNumericIndex(name); isNum {
			// Numeric non-index: convert (side effects) then no-op; never a stored property. [[Set]] => true.
			if err := vm.typedArraySet(ta, vm.taLength(ta), v); err != nil {
				return true, false, err
			}
			return true, true, nil
		}
	}
	if n, isBox := vm.boxedStringUnitLen(objRef); isBox { // String wrapper exotic [[Set]]: "length" + in-bounds chars
		if name == "length" {
			return true, false, nil // non-writable
		}
		if idx, isIdx := canonicalIndexString(name); isIdx && int(idx) < n {
			return true, false, nil // an in-bounds indexed char is non-writable
		}
	}
	return false, false, nil
}

// hasExoticSetKeys reports whether objRef is an object setExoticKey has arms for (an array, a typed
// array, a boxed primitive), so an interned-key [[Set]] on any other object skips reading the key's
// string back.
func (vm *VM) hasExoticSetKeys(objRef uint32) bool {
	internal := vm.objInternal(objRef)
	if internal == 0 {
		return false
	}
	switch vm.mem.Cell(mem.Ref(internal)).Tag {
	case value.TagElements, value.TagArrayDict, value.TagTypedArray, value.TagPrimitive:
		return true
	}
	return false
}

// setMemberRef is setMember's by-ref counterpart, for callers that already hold the canonical
// interned name ref (OpSetProp, via the const pool) — no table scan.
func (vm *VM) setMemberRef(objRef, keyRef uint32, v value.Value) error {
	_, err := vm.setMemberRefResult(objRef, keyRef, v)
	return err
}

// setMemberRefResult is setMemberRef reporting [[Set]] success (for strict-mode throw-on-failure).
// It is the [[Set]] behind the bytecode OpSetProp and the lowered tiers' SvcSetMember /
// SvcSetMemberDyn / SvcSetPropStaged, so the exotic key arms must be the same ones setMemberResult
// runs: a static name can be a typed array's canonical numeric key (`ta.Infinity = v`, `ta.NaN = v`)
// or a String box's "length", and a computed string key can be any index.
func (vm *VM) setMemberRefResult(objRef, keyRef uint32, v value.Value) (bool, error) {
	if vm.hasExoticSetKeys(objRef) && !vm.isSymbolKey(keyRef) {
		if handled, ok, err := vm.setExoticKey(objRef, vm.mem.ReadString(keyRef), v); handled {
			return ok, err
		}
	}
	return vm.setPropResult(objRef, keyRef, v)
}

// opSetProp executes OpSetProp: R[a][Strings[b]] = R[c]. The name is a constant, so its canonical
// interned ref comes straight from the const pool (propKeyRef) — no table scan. A nullish base is
// a TypeError; a non-object, non-nullish base ignores the write (sloppy-mode; strict-mode
// TypeError is a later refinement).
func (vm *VM) opSetProp(frame mem.Ref, a, b, c uint16, strict bool) error {
	keyRef, ok := vm.propKeyRef(b)
	if !ok {
		return badNameIndex(b)
	}
	obj := vm.getReg(frame, a)
	// Per-name inline cache, write side: [[Set]] on an OWN writable data property writes its box
	// and never consults the prototype chain, so a validated guard hit is the whole operation.
	// Plain objects only (see opGetProp: exotic receivers' special keys outrank entries); the flag
	// checks additionally exclude accessors, non-writable properties, and Module Namespace
	// exotics ([[Set]] must fail there regardless of entries).
	if obj.IsObjectLike() && vm.icRef != 0 && vm.objInternal(obj.Ref()) == 0 {
		objRef := obj.Ref()
		if eOff, ok := vm.directEntryOff(objRef, vm.readU32(vm.icRef, int(b)*value.ICEntrySize+value.ICIndexOff)); ok && vm.readU32(objRef, eOff+value.PropNameOff) == keyRef {
			flags := vm.readU32(objRef, eOff+value.PropFlagsOff)
			if flags&(value.PropAccessor|value.PropDeleted) == 0 && flags&value.PropWritable != 0 &&
				vm.readU32(objRef, value.ObjFlagsOff)&value.ObjModuleNamespace == 0 {
				vm.setEntryValue(objRef, objRef, eOff, vm.getReg(frame, c)) // inline (or through a scope object's shared box)
				return nil
			}
		}
	}
	return vm.setPropValue(obj, keyRef, vm.getReg(frame, c), strict)
}

// setPropValue is the value→value core of OpSetProp past the IC fast path (recv.name = v with an
// interned key), shared by the bytecode arm and the lowered tiers' SvcSetPropStaged fallback so
// the tiers agree byte-for-byte (including thrown messages).
func (vm *VM) setPropValue(obj value.Value, keyRef uint32, v value.Value, strict bool) error {
	if obj == value.Null || obj == value.Undefined {
		return vm.nullishNameError(obj, vm.mem.ReadString(keyRef), true)
	}
	if !obj.IsObjectLike() {
		// PutValue with a primitive base: ToObject(base), then [[Set]] with the ORIGINAL primitive as the
		// Receiver — so an inherited setter / proxy trap on the wrapper prototype runs. Creating an own data
		// property on the primitive receiver fails (a primitive can't gain one) → sloppy no-op / strict TypeError.
		boxed, berr := vm.toObject(obj)
		if berr != nil {
			return berr
		}
		okSet, serr := vm.setWithReceiver(boxed, keyRef, v, obj)
		if serr != nil {
			return serr
		}
		if !okSet {
			return vm.strictSetFail(strict, obj, keyRef)
		}
		return nil
	}
	okSet, err := vm.setMemberRefResult(obj.Ref(), keyRef, v)
	if err != nil {
		return err
	}
	if !okSet {
		return vm.strictSetFail(strict, obj, keyRef)
	}
	return nil
}

// strictSetFail turns a failed [[Set]] of keyRef on receiver into the strict-mode TypeError for why it
// failed, or a silent no-op in sloppy mode.
func (vm *VM) strictSetFail(strict bool, receiver value.Value, keyRef uint32) error {
	if !strict {
		return nil
	}
	return vm.setFailure(receiver, receiver, keyRef)
}

// setFailure is V8's TypeError for a [[Set]] of keyRef that returned false, the lookup having started
// at start (receiver itself, its wrapper for a primitive, or a super reference's base): a proxy's trap
// said so; the property found is read-only, or an accessor with no setter; or there was none to write
// and receiver cannot have one added.
func (vm *VM) setFailure(receiver, start value.Value, keyRef uint32) error {
	name := vm.keyName(keyRef)
	if !start.IsObjectLike() {
		boxed, err := vm.toObject(start)
		if err != nil {
			return err
		}
		start = boxed
	}
	for ref, depth := start.Ref(), 0; ref != 0 && depth < 1<<16; depth++ {
		if _, _, ok := vm.proxyParts(ref); ok {
			return vm.typeErr("'set' on proxy: trap returned falsish for property '" + name + "'")
		}
		if vm.isNamespace(ref) {
			return vm.readOnlyError(receiver, keyRef)
		}
		if elems := vm.arrayElements(ref); elems != 0 && ref == receiver.Ref() && receiver.IsObjectLike() && !vm.arrayLengthWritable(elems) {
			if idx, ok := canonicalIndexString(vm.keyNameForArray(keyRef)); ok && idx >= vm.readU32(elems, value.ElemLengthOff) {
				if !vm.isExtensible(ref) {
					return vm.typeErr("Cannot add property " + name + ", object is not extensible")
				}
				return vm.readOnlyError(receiver, vm.lengthKeyRef())
			}
		}
		if writable, ok := vm.dataAccessorWritable(ref, keyRef); ok {
			if !writable {
				return vm.readOnlyError(receiver, keyRef)
			}
			break
		}
		desc, err := vm.targetOwnDescriptor(ref, keyRef)
		if err != nil {
			return err
		}
		if desc != value.Undefined {
			if hasGet, _ := vm.descGet(desc, "get"); hasGet {
				if _, set := vm.descGet(desc, "set"); set == value.Undefined {
					return vm.typeErr("Cannot set property " + name + " of " + vm.NoSideEffectsToString(vm.refValue(ref)) + " which has only a getter")
				}
				break
			}
			if _, w := vm.descGet(desc, "writable"); !vm.toBoolean(w) {
				return vm.readOnlyError(receiver, keyRef)
			}
			break
		}
		ref = vm.readU32(ref, value.ObjProtoOff)
	}
	switch {
	case !receiver.IsObjectLike():
		return vm.typeErr("Cannot create property '" + name + "' on " + vm.typeName(receiver) + " '" + vm.NoSideEffectsToString(receiver) + "'")
	case start.Ref() != receiver.Ref():
		if _, ok := vm.dataAccessorWritable(receiver.Ref(), keyRef); ok {
			return vm.readOnlyError(receiver, keyRef)
		}
		if desc, err := vm.targetOwnDescriptor(receiver.Ref(), keyRef); err != nil || desc != value.Undefined {
			if err != nil {
				return err
			}
			return vm.readOnlyError(receiver, keyRef)
		}
	}
	if !vm.isExtensible(receiver.Ref()) {
		return vm.typeErr("Cannot add property " + name + ", object is not extensible")
	}
	return vm.readOnlyError(receiver, keyRef)
}

// readOnlyError is V8's TypeError for writing a read-only property keyRef of receiver.
func (vm *VM) readOnlyError(receiver value.Value, keyRef uint32) error {
	return vm.typeErr("Cannot assign to read only property '" + vm.keyName(keyRef) + "' of " + vm.typeName(receiver) + " '" +
		vm.NoSideEffectsToString(receiver) + "'")
}

// defineFailure is V8's TypeError for a [[DefineOwnProperty]] of keyRef on objRef that returned false.
func (vm *VM) defineFailure(objRef, keyRef uint32) error {
	if _, _, isProxy := vm.proxyParts(objRef); isProxy {
		if vm.isPrivateSymRef(keyRef) {
			return vm.typeErr(proxyPrivateMessage)
		}
		return vm.typeErr("'defineProperty' on proxy: trap returned falsish for property '" + vm.keyName(keyRef) + "'")
	}
	if desc, err := vm.targetOwnDescriptor(objRef, keyRef); err != nil || desc != value.Undefined {
		if err != nil {
			return err
		}
		return vm.typeErr("Cannot redefine property: " + vm.keyName(keyRef))
	}
	return vm.typeErr("Cannot define property " + vm.keyName(keyRef) + ", object is not extensible")
}

// setPrototypeFailure is V8's TypeError for a [[SetPrototypeOf]] of objRef that returned false;
// viaAccessor is the __proto__ setter's, whose proxy message names no property.
func (vm *VM) setPrototypeFailure(objRef uint32, viaAccessor bool) error {
	_, _, isProxy := vm.proxyParts(objRef)
	switch {
	case isProxy:
		if viaAccessor {
			return vm.typeErr("'setPrototypeOf' on proxy: trap returned falsish")
		}
		return vm.typeErr("'setPrototypeOf' on proxy: trap returned falsish for property 'undefined'")
	case objRef == vm.objectProto:
		return vm.typeErr("Immutable prototype object 'Object.prototype' cannot have their prototype set")
	case !vm.isExtensible(objRef):
		return vm.typeErr(vm.NoSideEffectsToString(vm.refValue(objRef)) + " is not extensible")
	}
	return vm.typeErr("Cyclic __proto__ value")
}

// deleteFailure is V8's TypeError for a strict-mode delete of keyRef from objRef that returned false.
func (vm *VM) deleteFailure(objRef, keyRef uint32) error {
	return vm.typeErr("Cannot delete property '" + vm.keyName(keyRef) + "' of " + vm.NoSideEffectsToString(vm.refValue(objRef)))
}

// typeName is typeof v.
func (vm *VM) typeName(v value.Value) string {
	_, name := vm.typeClass(v)
	return name
}

// opDeleteProp executes OpDeleteProp: R[a] = delete R[b][Strings[c]]. A nullish base is a
// TypeError; a non-object base has nothing to delete and yields true. The name is a constant,
// so its interned ref comes straight from the const pool (propKeyRef) — no table scan.
func (vm *VM) opDeleteProp(frame mem.Ref, a, b, c uint16, strict bool) error {
	keyRef, ok := vm.propKeyRef(c)
	if !ok {
		return badNameIndex(c)
	}
	res, err := vm.deletePropValue(vm.getReg(frame, b), keyRef, strict)
	if err != nil {
		return err
	}
	vm.setReg(frame, a, res)
	return nil
}

// deletePropValue is the value→value core of `delete o[keyRef]`, shared by the register VM
// (opDeleteProp) and the lowered tiers' SvcDeleteProp exit: a nullish base is a TypeError, a
// non-object base yields true, else the [[Delete]] result (a strict-mode failure on a
// non-configurable property is a TypeError; sloppy yields false).
func (vm *VM) deletePropValue(o value.Value, keyRef uint32, strict bool) (value.Value, error) {
	if o == value.Null || o == value.Undefined {
		return value.Undefined, vm.typeErr("Cannot convert undefined or null to object")
	}
	if !o.IsObjectLike() {
		return vm.deletePrimitive(o, keyRef, strict)
	}
	return vm.deleteRefValue(o.Ref(), keyRef, strict)
}

// deletePrimitive is delete on a primitive base: ToObject(base).[[Delete]], which only a String's
// wrapper can refuse, for its length and its indices.
func (vm *VM) deletePrimitive(o value.Value, keyRef uint32, strict bool) (value.Value, error) {
	if !o.IsString() {
		return value.True, nil
	}
	boxed, err := vm.toObject(o)
	if err != nil {
		return value.Undefined, err
	}
	return vm.deleteRefValue(boxed.Ref(), keyRef, strict)
}

// deleteRefValue is the shared [[Delete]] tail (proxy-aware) once the base is known to be an object:
// a strict-mode delete that fails (a non-configurable property — e.g. a module-namespace export) is a
// TypeError; sloppy mode yields false. Used by deletePropValue and deleteIndexValue.
func (vm *VM) deleteRefValue(objRef, keyRef uint32, strict bool) (value.Value, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		deleted, err := vm.proxyDelete(t, h, keyRef)
		if err != nil {
			return value.Undefined, err
		}
		if !deleted && strict {
			return value.Undefined, vm.typeErr("'deleteProperty' on proxy: trap returned falsish for property '" + vm.keyName(keyRef) + "'")
		}
		return value.Bool(deleted), nil
	}
	if err := vm.deferredTouch(objRef, keyRef); err != nil { // [[Delete]] consults GetModuleExportsList
		return value.Undefined, err
	}
	if vm.deleteProp(objRef, keyRef) {
		return value.True, nil
	}
	if strict {
		return value.Undefined, vm.deleteFailure(objRef, keyRef)
	}
	return value.False, nil
}

// keyName renders a property key for an error message: a string as it is, a symbol as
// Symbol(description).
func (vm *VM) keyName(keyRef uint32) string {
	if vm.isSymbolKey(keyRef) {
		return vm.symbolString(value.NewSymbol(keyRef))
	}
	return vm.mem.ReadString(keyRef)
}

// keyIndexName is the text of a key for the paths it only answers an array index, a canonical numeric
// key or "length" for: "" for a symbol and for an interned key that is neither "length" nor canonical
// numeric, which no such case matches, so that text is not copied.
func (vm *VM) keyIndexName(keyRef uint32) string {
	if s := vm.keyIndexView(keyRef); s == "" || keyRef == vm.lengthKey && keyRef != 0 {
		return s
	}
	return vm.mem.ReadString(mem.Ref(keyRef))
}

// keyIndexView is keyIndexName without the copy: the text aliases the arena, good until it next
// allocates, for a test that keeps nothing of it.
func (vm *VM) keyIndexView(keyRef uint32) string {
	if vm.isSymbolKey(keyRef) {
		return ""
	}
	if vm.lengthKey != 0 && vm.internedKey(keyRef) && vm.mem.Cell(mem.Ref(keyRef)).Aux&value.StrCanonNumeric == 0 {
		if keyRef == vm.lengthKey {
			return "length"
		}
		return ""
	}
	return vm.mem.ViewString(mem.Ref(keyRef))
}

// internedKey reports whether keyRef is an interned string, the one key its text has.
func (vm *VM) internedKey(keyRef uint32) bool {
	c := vm.mem.Cell(mem.Ref(keyRef))
	return c.Tag == value.TagString && c.Aux&value.StrInterned != 0
}

// opDeleteIndex executes OpDeleteIndex: R[a] = delete R[b][R[c]] with a dynamic key. A nullish
// base is a TypeError; a non-object base yields true. Deleting an array index (creating a hole
// in the dense element store) is a later refinement, so it is a successful no-op; every other
// key deletes the named own property.
func (vm *VM) opDeleteIndex(frame mem.Ref, a, b, c uint16, strict bool) error {
	res, err := vm.deleteIndexValue(vm.getReg(frame, b), vm.getReg(frame, c), strict)
	if err != nil {
		return err
	}
	vm.setReg(frame, a, res)
	return nil
}

// deleteIndexValue is the value→value core of `delete o[k]` with a dynamic key, shared by the
// register VM (opDeleteIndex) and the lowered tiers' SvcDeleteIndex exit: a nullish base is a
// TypeError, a non-object base yields true, else ToPropertyKey(k) is deleted (an array index holes
// the dense slot; a symbol key keeps its identity) via the shared object-delete tail.
func (vm *VM) deleteIndexValue(o, k value.Value, strict bool) (value.Value, error) {
	if o == value.Null || o == value.Undefined {
		return value.Undefined, vm.typeErr("Cannot convert undefined or null to object")
	}
	if vm.isPrivateSymbol(k) {
		if vm.privateSymDelete(o, k.Ref()) {
			return value.True, nil
		}
		if strict {
			return value.Undefined, vm.deleteFailure(o.Ref(), k.Ref())
		}
		return value.False, nil
	}
	keyRef, err := vm.propKeyOf(k)
	if err != nil {
		return value.Undefined, err
	}
	if !o.IsObjectLike() {
		return vm.deletePrimitive(o, keyRef, strict)
	}
	return vm.deleteRefValue(o.Ref(), keyRef, strict)
}

// forInAlive is the for-in VISIT check: should the snapshot key still be yielded for obj? The key set
// is a SNAPSHOT (enumKeys), while EnumerateObjectProperties is a generator that re-consults
// [[GetOwnProperty]] as each key comes up, and does not visit a property deleted before it is reached
// — so the loop skips a key this reports false for. A primitive source never yielded keys in the first
// place. Shared by the bytecode OpForInAlive dispatch and the lowered SvcForInAlive, so the tiers
// cannot drift.
//
// With no Proxy in the chain the whole question is presence: nothing observable can run, and enumKeys
// already settled enumerability from the raw flags. A Proxy anywhere makes the visit a real
// [[GetOwnProperty]] — the descriptor's existence AND its enumerable attribute are what the snapshot
// deliberately did not ask for (see forInVisit).
func (vm *VM) forInAlive(key, obj value.Value) (value.Value, error) {
	if !obj.IsObjectLike() {
		return value.True, nil
	}
	keyRef, name, ok := vm.internedHasKey(key)
	if !ok {
		var kerr error
		if keyRef, name, kerr = vm.propKeyArg(key); kerr != nil {
			return value.Undefined, kerr
		}
	}
	if vm.anyProxy && vm.chainHasProxy(obj.Ref()) {
		alive, verr := vm.forInVisit(obj.Ref(), keyRef, name)
		if verr != nil {
			return value.Undefined, verr
		}
		return value.Bool(alive), nil
	}
	has, herr := vm.hasPropertyRef(obj.Ref(), keyRef, name)
	if herr != nil {
		return value.Undefined, herr
	}
	return value.Bool(has), nil
}

// chainHasProxy reports whether objRef or any RAW prototype link above it is a Proxy. Only a proxy can
// make [[GetPrototypeOf]] answer something other than the stored slot, so the raw walk cannot miss the
// FIRST proxy — and finding the first is all the caller needs to decide it must take the trap-aware
// walk from the start.
func (vm *VM) chainHasProxy(objRef uint32) bool {
	for o := objRef; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if _, _, ok := vm.proxyParts(o); ok {
			return true
		}
	}
	return false
}

// forInVisit answers the visit-time question for a chain containing a Proxy: walk from objRef the way
// EnumerateObjectProperties does, and let the FIRST level that owns the key decide. That is exactly the
// spec's shape — a level adds the key to `visited` (shadowing every level above) when its
// [[GetOwnProperty]] is not undefined, and yields it only when that descriptor is enumerable — so a key
// the proxy no longer owns falls through to the prototype that does, and one it owns non-enumerably is
// skipped without unmasking the prototype's.
//
// An ordinary level answers the same question with forInOwnLevel, which reads the own property's
// [[Enumerable]] attribute — NOT bare presence. A key can reach this walk from a PROXY level (the
// snapshot takes [[OwnPropertyKeys]] verbatim there), so "enumKeys already settled enumerability for
// ordinary levels" does not hold for it: presence alone yielded an array's or a String object's
// non-enumerable implicit `length`, and let an out-of-range index walk past a typed array that
// [[HasProperty]] stops dead.
func (vm *VM) forInVisit(objRef, keyRef uint32, name string) (bool, error) {
	defer vm.releaseRoots(vm.holdRoots())
	for o, proxyLinks := objRef, 0; o != 0; {
		t, h, isProxy := vm.proxyParts(o)
		if !isProxy {
			if vm.anyDeferredNs { // [[GetOwnProperty]] consults GetModuleExportsList — see readMember
				if err := vm.deferredTouch(o, keyRef); err != nil {
					return false, err
				}
			}
			if yield, decided := vm.forInOwnLevel(o, keyRef, name); decided {
				return yield, nil
			}
			o = vm.readU32(o, value.ObjProtoOff)
			continue
		}
		proxyLinks++
		if proxyLinks > enumMaxProxyLinks { // only a proxy link can close a cycle — see enumMaxProxyLinks
			return false, vm.throwRange("Maximum call stack size exceeded")
		}
		vm.holdRoots(vm.refValue(o)) // as enumKeys holds a level across its trap
		desc, err := vm.proxyGetOwnProperty(t, h, keyRef)
		if err != nil {
			return false, err // a revoked proxy, or a throwing trap: the visit propagates it
		}
		if desc != value.Undefined {
			_, ev := vm.descGet(desc, "enumerable")
			return vm.toBoolean(ev), nil
		}
		proto, perr := vm.getProtoResult(o) // through o: the trap may have revoked it
		if perr != nil {
			return false, perr
		}
		if !proto.IsObjectLike() {
			return false, nil
		}
		o = proto.Ref()
	}
	return false, nil
}

// forInOwnLevel is [[GetOwnProperty]] for an ORDINARY level of the for-in walk, reduced to the two bits
// the visit needs: decided=true means this level OWNS the key and therefore settles the visit outright —
// it enters the spec's `visited` set, shadowing every level above — and yield is that own property's
// [[Enumerable]] attribute. decided=false means the level does not own the key and the walk continues to
// its [[Prototype]].
//
// The exotic own-key rules are the point. An Array's and a String object's `length`, and an array index
// whose element flags cleared PropEnumerable, are own and NON-enumerable: they shadow without being
// yielded. An integer-indexed exotic goes further — [[HasProperty]] (10.4.5.2) answers a canonical
// numeric index HERE and never consults the prototype, so an invalid index is decided false rather than
// falling through. A Proxy anywhere on the chain can put any of those names into the snapshot verbatim
// via [[OwnPropertyKeys]], which is exactly when reading them back off the receiver matters.
func (vm *VM) forInOwnLevel(objRef, keyRef uint32, name string) (yield, decided bool) {
	if elems := vm.arrayElements(objRef); elems != 0 {
		if name == "length" {
			return false, true // an Array's `length` is own, { [[Enumerable]]: false }
		}
		if idx, ok := canonicalIndexString(name); ok {
			if idx < vm.readU32(elems, value.ElemLengthOff) && idx < vm.readU32(elems, value.ElemCapOff) &&
				!vm.rawSlot(elems, idx).IsMissing() {
				return vm.elemFlags(elems, idx)&value.PropEnumerable != 0, true
			}
			// a hole within cap, an index evicted to a named accessor, the sparse tail [cap, length), or
			// an index at/above length: the named-entry scan below decides
		}
	} else if dict := vm.arrayDict(objRef); dict != 0 { // sparse (dictionary) array
		if name == "length" {
			return false, true
		}
		if idx, ok := canonicalIndexString(name); ok {
			if _, flags, found := vm.dictGet(dict, idx); found {
				return flags&value.PropEnumerable != 0, true
			}
			// absent in the dict — may be an accessor evicted to a named entry (scan below)
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		if idx, ok := canonicalIndexString(name); ok {
			return !vm.taDetached(ta) && idx < vm.taLength(ta), true // valid index: own + enumerable
		}
		if _, ok := canonicalNumericIndex(name); ok {
			return false, true // "-0"/"1.5"/"NaN"…: absent, and not looked up on the prototype
		}
	}
	if n, ok := vm.boxedStringUnitLen(objRef); ok { // String exotic: indexed units + length
		if name == "length" {
			return false, true
		}
		if idx, ok := canonicalIndexString(name); ok && int(idx) < n {
			return true, true // StringGetOwnProperty: { [[Enumerable]]: true }
		}
		// An OUT-OF-RANGE index is merely absent here. Unlike an integer-indexed exotic, a String
		// object does look it up on the prototype — node and bun both yield one from a proxy there.
	}
	// ownEntry (not a raw forEachEntry scan) so a lazy function's deferred tail materializes first.
	if _, _, flags, found := vm.ownEntry(objRef, keyRef); found {
		return flags&value.PropEnumerable != 0, true
	}
	return false, false
}

// spreadData is opSpread with no key excluded of an ordinary object srcRef whose own properties are
// all data properties under string keys that are not array indices, into an ordinary object dstRef
// other than it. No getter or trap can run, so nothing changes srcRef mid-copy: its keys need no
// snapshot and each value is read where it lies. It reports false, having copied nothing, for any
// other pair.
func (vm *VM) spreadData(dstRef, srcRef uint32) (bool, error) {
	if dstRef == srcRef || vm.objInternal(srcRef) != 0 || vm.objInternal(dstRef) != 0 ||
		vm.readU32(srcRef, value.ObjFlagsOff)&(value.ObjBoxedProps|value.ObjModuleNamespace) != 0 {
		return false, nil
	}
	plain := true
	vm.forEachEntry(srcRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		flags := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if flags&value.PropPrivate != 0 {
			return true
		}
		if flags&value.PropAccessor != 0 || vm.isSymbolKey(nameRef) || vm.entryValue(cellRef, eOff).IsMissing() {
			plain = false
		} else if name := vm.keyIndexName(nameRef); name != "" {
			_, isIndex := canonicalIndexString(name)
			plain = !isIndex
		}
		return plain
	})
	if !plain {
		return false, nil
	}
	// A key dstRef lacks, when it may gain keys, is the append CreateDataProperty ends in.
	add := vm.isExtensible(dstRef) && !vm.isNamespace(dstRef)
	var err error
	vm.forEachEntry(srcRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.readU32(cellRef, eOff+value.PropFlagsOff)&(value.PropEnumerable|value.PropPrivate) != value.PropEnumerable {
			return true
		}
		if err = vm.poll(); err != nil {
			return false
		}
		v := vm.entryValue(cellRef, eOff)
		if add {
			if _, _, _, found := vm.ownEntry(dstRef, nameRef); !found {
				err = vm.appendProp(dstRef, nameRef, v, value.DefaultDataAttrs)
				return err == nil
			}
		}
		_, err = vm.createDataProperty(dstRef, nameRef, vm.keyIndexName(nameRef), v)
		return err == nil
	})
	return true, err
}

// opSpread copies src's own enumerable properties into the object dst — CopyDataProperties, used by
// object spread `{ ...src }` and object rest `{ ...r }`. Getters are invoked (the result is a DATA
// property on dst, not a copied accessor). A string source contributes its indexed code units (To
// Object); other primitives and null/undefined contribute nothing. Keys are visited in
// [[OwnPropertyKeys]] order — integer indices ascending, then string then symbol keys in insertion
// order — and snapshotted before any Get runs, so a getter that mutates src cannot change the key set.
//
// Every branch writes with createDataProperty, never setProp. CopyDataProperties (7.3.25) step 5.c.iii
// is CreateDataPropertyOrThrow — a [[DefineOwnProperty]], which never consults dst's prototype chain.
// With [[Set]], a `__proto__` key would reach Object.prototype's setter and replace the fresh object's
// prototype, making object rest a prototype-pollution sink, and an inherited non-writable property or
// throwing setter would drop values or raise spuriously. Object.assign IS specified on [[Set]]; do not
// unify them.
func (vm *VM) opSpread(dst, src value.Value, excluded []value.Value) error {
	dstRef := dst.Ref()
	// CopyDataProperties tests excludedItems BEFORE [[GetOwnProperty]] and [[Get]], so an excluded key
	// must never reach a proxy trap or a getter. Property keys are interned, so compare by key REF:
	// resolve each excluded value to its canonical key once, then every skip is a map hit.
	var exclRefs map[uint32]bool
	if len(excluded) > 0 {
		exclRefs = make(map[uint32]bool, len(excluded))
		for _, e := range excluded {
			kr, err := vm.propKeyOf(e) // e is already a property key (ToPropertyKey ran at the pattern)
			if err != nil {
				return err
			}
			exclRefs[kr] = true
		}
	}
	skip := func(keyRef uint32) bool { return exclRefs != nil && exclRefs[keyRef] }
	if src.IsString() { // ToObject(string): the own enumerable properties are the indexed code units
		units := wtf8.Decode(vm.strContentBE(src.Ref()))
		for i := range units {
			if err := vm.poll(); err != nil {
				return err
			}
			name := strconv.Itoa(i)
			key, err := vm.internPropKey(name)
			if err != nil {
				return err
			}
			if skip(key) {
				continue
			}
			ch, err := vm.AllocString(wtf8.Encode(units[i : i+1]))
			if err != nil {
				return err
			}
			if _, err := vm.createDataProperty(dstRef, key, name, ch); err != nil {
				return err
			}
		}
		return nil
	}
	if !src.IsObjectLike() {
		return nil // number / boolean / symbol / null / undefined: nothing to copy
	}
	srcRef := src.Ref()
	if exclRefs == nil {
		if done, err := vm.spreadData(dstRef, srcRef); done || err != nil {
			return err
		}
	}
	// A Proxy source follows the spec CopyDataProperties exactly: [[OwnPropertyKeys]] in the ownKeys
	// trap's returned order (NOT reordered integer-first), then per key [[GetOwnProperty]] (skip
	// absent / non-enumerable, never calling [[Get]] for them) then [[Get]] → CreateDataProperty.
	if t, h, ok := vm.proxyParts(srcRef); ok {
		keys, err := vm.proxyOwnKeys(t, h)
		if err != nil {
			return err
		}
		// The keys live in Go alone while each key's traps and getter run.
		defer vm.releaseRoots(vm.holdRoots(keys...))
		for _, k := range keys {
			kr, name, kerr := vm.propKeyArg(k)
			if kerr != nil {
				return kerr
			}
			if skip(kr) { // step 6.b — excluded BEFORE [[GetOwnProperty]]
				continue
			}
			desc, derr := vm.ownDescriptorResult(srcRef, kr) // through src: a trap may have revoked it
			if derr != nil {
				return derr
			}
			if desc == value.Undefined {
				continue
			}
			en, eerr := vm.getMember(desc.Ref(), "enumerable")
			if eerr != nil {
				return eerr
			}
			if !vm.toBoolean(en) {
				continue
			}
			v, verr := vm.readMember(src, srcRef, kr)
			if verr != nil {
				return verr
			}
			if _, cerr := vm.createDataProperty(dstRef, kr, name, v); cerr != nil {
				return cerr
			}
		}
		return nil
	}
	if elems := vm.arrayElements(srcRef); elems != 0 { // array indexed elements (integer keys, already ascending)
		length := vm.readU32(elems, value.ElemLengthOff)
		for i := range length {
			if err := vm.poll(); err != nil {
				return err
			}
			// A HOLE is not an own property, so EnumerableOwnPropertyNames never lists it and
			// CopyDataProperties never copies it: `{...[1,,3]}` has keys 0 and 2, not 0,1,2. Copying
			// the whole 0..length span also made a sparse array quadratic in its LENGTH rather than
			// its element count — `a[100]=7` on a 3-element array produced 101 properties.
			if vm.rawSlot(elems, i).IsMissing() {
				continue
			}
			name := strconv.FormatUint(uint64(i), 10)
			key, err := vm.internPropKey(name)
			if err != nil {
				return err
			}
			if skip(key) {
				continue
			}
			if _, err := vm.createDataProperty(dstRef, key, name, vm.elemAt(elems, i)); err != nil {
				return err
			}
		}
	} else if dict := vm.arrayDict(srcRef); dict != 0 { // a sparse array's enumerable index entries, ascending
		for _, idx := range vm.dictSortedKeys(dict) {
			if err := vm.poll(); err != nil {
				return err
			}
			v, flags, _ := vm.dictGet(dict, idx)
			if flags&value.PropEnumerable == 0 {
				continue
			}
			name := strconv.FormatUint(uint64(idx), 10)
			key, err := vm.internPropKey(name)
			if err != nil {
				return err
			}
			if skip(key) {
				continue
			}
			if _, err := vm.createDataProperty(dstRef, key, name, v); err != nil {
				return err
			}
		}
	}
	// An Integer-Indexed exotic's [[OwnPropertyKeys]] (10.4.5.6 step 1) lists 0..length-1 ahead of every
	// other key, and each is an own enumerable data property — so `{...new Uint8Array([7,8])}` is
	// {"0":7,"1":8}. Neither the array nor the named-entry scan sees them (the elements live in the
	// backing buffer, not in the entry chain), which is why spread and object rest produced {}. The
	// length is re-read each iteration: it is derived live from the buffer for a length-tracking view.
	if ta := vm.typedArrayParts(srcRef); ta != 0 {
		for i := uint32(0); i < vm.taLength(ta); i++ {
			if err := vm.poll(); err != nil {
				return err
			}
			name := strconv.FormatUint(uint64(i), 10)
			key, err := vm.internPropKey(name)
			if err != nil {
				return err
			}
			if skip(key) {
				continue
			}
			el, err := vm.typedArrayGet(ta, i)
			if err != nil {
				return err
			}
			if _, err := vm.createDataProperty(dstRef, key, name, el); err != nil {
				return err
			}
		}
	}
	// A String exotic's indexed code units are own enumerable properties too (10.4.3, StringGetOwn
	// Property), and they are not in the entry chain either: `{...Object("ab")}` is {"0":"a","1":"b"}.
	// The `src.IsString()` arm above only covers the PRIMITIVE spread — ToObject on it makes a fresh
	// wrapper, so a wrapper handed in directly (or an object rest over one) took none of these paths.
	if prim, ok := vm.boxedPrimitive(srcRef); ok && prim.IsString() {
		units := wtf8.Decode(vm.strContentBE(prim.Ref())) // same shape as the primitive arm, on [[StringData]]
		for i := range units {
			name := strconv.Itoa(i)
			key, err := vm.internPropKey(name)
			if err != nil {
				return err
			}
			if skip(key) {
				continue
			}
			ch, err := vm.AllocString(wtf8.Encode(units[i : i+1]))
			if err != nil {
				return err
			}
			if _, err := vm.createDataProperty(dstRef, key, name, ch); err != nil {
				return err
			}
		}
	}
	// Snapshot the named own keys in [[OwnPropertyKeys]] order — the KEY LIST only. 7.3.25 calls
	// [[OwnPropertyKeys]] once (step 5) but re-performs [[GetOwnProperty]] INSIDE the per-key loop
	// (step 6.c.i), after every preceding Get has already run, so presence and [[Enumerable]] are
	// re-read live below: a getter may delete a later sibling or change its enumerability. A private
	// field is not an own property at all, so it is the one thing filtered at snapshot time.
	//
	// The string keys -- usually all of them -- collect on vm.refStack from this call's mark (a getter
	// below may spread another object above it); index and symbol keys are rare and kept apart.
	type ikey struct{ idx, nameRef uint32 }
	var ints []ikey
	var syms []uint32
	base := len(vm.refStack)
	defer func() { vm.refStack = vm.refStack[:base] }()
	vm.forEachEntry(srcRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if vm.readU32(cellRef, eOff+value.PropFlagsOff)&value.PropPrivate != 0 {
			return true // a private field is not a property key, so [[OwnPropertyKeys]] never lists it
		}
		switch {
		case vm.isSymbolKey(nameRef):
			syms = append(syms, nameRef)
		default:
			if idx, ok := canonicalIndexString(vm.mem.ViewString(nameRef)); ok {
				ints = append(ints, ikey{idx, nameRef})
			} else {
				vm.refStack = append(vm.refStack, nameRef)
			}
		}
		return true
	})
	ordered := vm.refStack[base:len(vm.refStack):len(vm.refStack)]
	if len(ints) != 0 || len(syms) != 0 {
		sort.Slice(ints, func(i, j int) bool { return ints[i].idx < ints[j].idx })
		strs := ordered
		ordered = make([]uint32, 0, len(ints)+len(strs)+len(syms))
		for _, ik := range ints {
			ordered = append(ordered, ik.nameRef)
		}
		ordered = append(ordered, strs...)
		ordered = append(ordered, syms...)
	}
	for _, nameRef := range ordered {
		if err := vm.poll(); err != nil {
			return err
		}
		if skip(nameRef) { // excluded before [[GetOwnProperty]], so no trap and no getter runs
			continue
		}
		// step 6.c.i/ii — [[GetOwnProperty]] re-performed HERE, not at snapshot time: a key an earlier
		// getter deleted is absent (skip it, and do not Get it — that would walk the PROTOTYPE chain
		// and copy an inherited value under an own key), and one it made non-enumerable is skipped too.
		_, _, flags, found := vm.ownEntry(srcRef, nameRef)
		if !found || flags&value.PropEnumerable == 0 {
			continue
		}
		v, err := vm.readMember(src, srcRef, nameRef) // Get — invokes a getter
		if err != nil {
			return err
		}
		if _, err := vm.createDataProperty(dstRef, nameRef, vm.keyIndexName(nameRef), v); err != nil {
			return err
		}
	}
	return nil
}

// propName resolves a property-name operand — a constant-pool index of a StringConst, the
// same encoding a string literal uses — to its name string. The loader has already turned
// the StringConst into a live heap string in consts, so this reads that string's bytes. An
// out-of-range index or a non-string constant is malformed bytecode.
func (vm *VM) propName(idx uint16) (string, bool) {
	if uint32(idx) >= vm.numConsts {
		return "", false
	}
	c := vm.readConst(idx)
	if !c.IsString() {
		return "", false
	}
	return vm.mem.ReadString(c.Ref()), true
}

// nullishName returns "null" or "undefined" for a TypeError message.
func nullishName(v value.Value) string {
	if v == value.Null {
		return "null"
	}
	return "undefined"
}

// nullishNameError is V8's TypeError for reading (or, with set, writing) the property name of a
// nullish base.
func (vm *VM) nullishNameError(base value.Value, name string, set bool) error {
	if set {
		return vm.typeErr("Cannot set properties of " + nullishName(base) + " (setting '" + name + "')")
	}
	return vm.typeErr("Cannot read properties of " + nullishName(base) + " (reading '" + name + "')")
}

// nullishKeyError is nullishNameError for a computed key, named as V8's NoSideEffectsToMaybeString
// renders it (a symbol as Symbol(desc); an object key's toString does not run, and one it has no
// string for is left out); reading Symbol.iterator says the base is not iterable.
func (vm *VM) nullishKeyError(base, key value.Value, set bool) error {
	if !set && key.IsSymbol() && key.Ref() == vm.symIterator {
		return vm.typeErr(nullishName(base) + " is not iterable (cannot read property Symbol(Symbol.iterator))")
	}
	if name, ok := vm.noSideEffectsToMaybeString(key); ok {
		return vm.nullishNameError(base, name, set)
	}
	if set {
		return vm.typeErr("Cannot set properties of " + nullishName(base))
	}
	return vm.typeErr("Cannot read properties of " + nullishName(base))
}

// typeErr returns the error throwing a new TypeError(msg).
func (vm *VM) typeErr(msg string) error {
	thrown, err := vm.typeError(msg)
	if err != nil {
		return err
	}
	return &ThrownError{Value: thrown}
}
