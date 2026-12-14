package runtime

import (
	"math"
	"strconv"

	"github.com/samyfodil/warp/internal/value"
)

// Internal fields (V8's ObjectTemplate::SetInternalFieldCount, Object::GetInternalField and
// SetInternalField): a host object's fixed-index value slots, held in one closure-context cell (the
// shared TagContext layout: no parent, n tagged Values) that a private element of the object refers
// to. A host gives the object its fields as it constructs it, so they are its first entry and every
// host object finds them at one index: a read checks that entry's name and loads the slot, with no
// key lookup however many fields the object has. The entry holds the context itself, not a box (no
// host holds a ref to the element), so the collector traces it as any entry's value; a slot write
// goes through the context write barrier.

const internalFieldsKey = hostPrivatePrefix + "internalFields"

// SetInternalFieldCount gives the object v n internal fields, every one undefined. An object that
// already has internal fields keeps them.
func (vm *VM) SetInternalFieldCount(v value.Value, n int) error {
	if !v.IsObjectLike() {
		return vm.throwType("internal fields on a primitive")
	}
	if n < 0 || n > math.MaxUint16 {
		return vm.throwRange("internal field count out of range")
	}
	if _, err := vm.InternalFieldsKey(); err != nil {
		return err
	}
	objRef := v.Ref()
	if _, _, ok := vm.internalFields(objRef); ok {
		return nil
	}
	ctx, err := vm.heap.AllocContext(0, uint16(n))
	if err != nil {
		return err
	}
	count := vm.readU32(objRef, value.ObjCountOff)
	cellRef, eOff, err := vm.appendSlot(objRef, count)
	if err != nil {
		return err
	}
	vm.writeU32(cellRef, eOff+value.PropNameOff, vm.internalKey)
	vm.writeCellValue(cellRef, eOff+value.PropValueOff, value.NewContext(ctx))
	vm.writeU32(cellRef, eOff+value.PropFlagsOff, value.PropPrivate)
	vm.writeU32(objRef, value.ObjCountOff, count+1)
	vm.internalAt = count
	return vm.objHashAfterAppend(objRef, vm.internalKey, cellRef, eOff, count+1)
}

// InternalFieldsKey is the interned key of the private entry an object's internal fields are in, as
// a string value, which a native kernel compares by ref.
func (vm *VM) InternalFieldsKey() (value.Value, error) {
	if vm.internalKey == 0 {
		k, err := vm.internPropKey(internalFieldsKey)
		if err != nil {
			return value.Undefined, err
		}
		vm.internalKey = k
	}
	return value.NewString(vm.internalKey), nil
}

// fieldsCacheSize is the number of vm.fieldsCache's entries, a power of two.
const fieldsCacheSize = 128

// fieldsEntry is an object of fieldsCache, the context cell of its internal fields and their count.
type fieldsEntry struct{ obj, ctx, n uint32 }

// CachedInternalFields is InternalFieldsOf of the object objRef when the VM's cache of internal fields
// holds it, ok false otherwise: a probe with no call in it, which a host's field access inlines before
// it calls InternalFieldsOf.
func (vm *VM) CachedInternalFields(objRef uint32) (uint32, int, bool) {
	e := &vm.fieldsCache[(objRef>>3)&(fieldsCacheSize-1)]
	if e.obj != objRef || objRef == 0 || vm.fieldsGen != vm.mem.SweepGen() {
		return 0, 0, false
	}
	return e.ctx, int(e.n), true
}

// internalFields is the context cell of objRef's internal fields and their count: fieldsCache's,
// else looked for first at internalAt, the entry index they were found at last.
func (vm *VM) internalFields(objRef uint32) (uint32, int, bool) {
	if ctx, n, ok := vm.CachedInternalFields(objRef); ok {
		return ctx, n, true
	}
	return vm.internalFieldsMiss(objRef)
}

// internalFieldsMiss is internalFields of an object fieldsCache does not hold.
func (vm *VM) internalFieldsMiss(objRef uint32) (uint32, int, bool) {
	if g := vm.mem.SweepGen(); g != vm.fieldsGen {
		vm.fieldsCache = [fieldsCacheSize]fieldsEntry{}
		vm.fieldsGen = g
	}
	ctx, ok := vm.lookupInternalFields(objRef)
	if !ok {
		return 0, 0, false
	}
	n := uint32(vm.heap.ContextLen(ctx))
	vm.fieldsCache[(objRef>>3)&(fieldsCacheSize-1)] = fieldsEntry{objRef, ctx, n}
	return ctx, int(n), true
}

func (vm *VM) lookupInternalFields(objRef uint32) (uint32, bool) {
	k := vm.internalKey
	if k == 0 {
		return 0, false
	}
	if vm.internalAt < vm.readU32(objRef, value.ObjCountOff) {
		c, o := vm.heap.EntryAt(objRef, vm.internalAt)
		if vm.readU32(c, o+value.PropNameOff) == k &&
			vm.readU32(c, o+value.PropFlagsOff)&(value.PropPrivate|value.PropDeleted) == value.PropPrivate {
			if raw := vm.entryRaw(c, o); raw.IsContext() {
				return raw.Ref(), true
			}
		}
	}
	c, o, ok := vm.privateEntryLoc(objRef, k)
	if !ok {
		return 0, false
	}
	raw := vm.entryRaw(c, o)
	if !raw.IsContext() {
		return 0, false
	}
	vm.internalAt = vm.heap.EntryIndex(objRef, c, o)
	return raw.Ref(), true
}

// InternalFieldCount is how many internal fields v has, 0 for a value with none.
func (vm *VM) InternalFieldCount(v value.Value) int {
	if !v.IsObjectLike() {
		return 0
	}
	_, n, _ := vm.internalFields(v.Ref())
	return n
}

// GetInternalField is v's internal field i; ok is false when v has no field i.
func (vm *VM) GetInternalField(v value.Value, i int) (value.Value, bool) {
	if !v.IsObjectLike() {
		return value.Undefined, false
	}
	ctx, n, ok := vm.internalFields(v.Ref())
	if !ok || uint(i) >= uint(n) {
		return value.Undefined, false
	}
	return vm.heap.ReadContextSlot(ctx, uint16(i)), true
}

// SetInternalField stores x in v's internal field i, a TypeError when v has no field i.
func (vm *VM) SetInternalField(v value.Value, i int, x value.Value) error {
	if v.IsObjectLike() {
		if ctx, n, ok := vm.internalFields(v.Ref()); ok && uint(i) < uint(n) {
			vm.heap.WriteContextSlot(ctx, uint16(i), x)
			return nil
		}
	}
	return vm.throwType("no internal field " + strconv.Itoa(i))
}

// InternalFieldsOf is v's internal fields' context and their count, 0 for a value with none: a host
// that touches several fields of one object resolves them once (ReadFieldAt, WriteFieldAt).
func (vm *VM) InternalFieldsOf(v value.Value) (uint32, int) {
	if !v.IsObjectLike() {
		return 0, 0
	}
	ctx, n, _ := vm.internalFields(v.Ref())
	return ctx, n
}

// ReadFieldAt is field i of the fields ctx InternalFieldsOf gave; i is below their count.
func (vm *VM) ReadFieldAt(ctx uint32, i int) value.Value {
	return vm.heap.ReadContextSlot(ctx, uint16(i))
}

// WriteFieldAt stores x in field i of the fields ctx InternalFieldsOf gave; i is below their count.
func (vm *VM) WriteFieldAt(ctx uint32, i int, x value.Value) {
	vm.heap.WriteContextSlot(ctx, uint16(i), x)
}
