package runtime

import (
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/value"
)

// callGetter is a property read's call of getter with this = recv. A field-test getter
// (js.FastFieldTest) answers with no call where its kernel would, as a read in machine code does: the
// bytecode tier's and Go's reads of a stream's flags cost a host call each otherwise.
func (vm *VM) callGetter(getter, recv value.Value) (value.Value, error) {
	if v, ok := vm.fieldTestAnswer(getter, recv); ok {
		return v, nil
	}
	return vm.Call(getter, recv, nil)
}

// fieldTestAnswer is handFieldGet's answer for a read of field-test getter getter on recv; ok is false
// where the kernel hands off to the getter's Go function (and for any other getter). The data is
// SetFastPath's: [0] the internal fields' key, [1] the state's key, [2] the field, [3..6] the masks
// and values, [7] the state's field count, and with a second state [8] its field count and [9] its key.
func (vm *VM) fieldTestAnswer(getter, recv value.Value) (value.Value, bool) {
	if recv.Kind != value.KindObject || !getter.IsFunction() {
		return value.Undefined, false
	}
	cell := vm.objInternal(getter.Ref())
	if cell == 0 {
		return value.Undefined, false
	}
	if k, ok := vm.hostKernel(cell); !ok || k != jitcore.HandFieldGetter {
		return value.Undefined, false
	}
	data := vm.readU32(cell, value.FuncFastDataOff)
	if data == 0 {
		return value.Undefined, false
	}
	elems := vm.arrayElements(data)
	if elems == 0 {
		return value.Undefined, false
	}
	n := vm.readU32(elems, value.ElemLengthOff)
	if n < 8 {
		return value.Undefined, false
	}
	key := vm.elemAt(elems, 1)
	for pass := uint32(0); ; pass++ {
		hold, ok := vm.fieldTestHolds(recv.Ref(), elems, key, 7+pass)
		switch {
		case !ok:
			return value.Undefined, false
		case !hold:
			return value.False, true
		case pass == 1 || n < 10:
			return value.True, true
		}
		key = vm.elemAt(elems, 9)
	}
}

// fieldTestHolds is one state's test of fieldTestAnswer: recv's own plain property key holds an
// object whose first entry is its internal fields, data[count] of them, field data[2] a Number whose
// bits pass both clauses. ok is false where the kernel hands off.
func (vm *VM) fieldTestHolds(recv uint32, data uint32, key value.Value, count uint32) (hold, ok bool) {
	if !key.IsString() {
		return false, false
	}
	eCell, eOff, flags, found := vm.ownEntry(recv, key.Ref())
	if !found || flags&(value.PropAccessor|value.PropDeleted|value.PropPrivate) != 0 {
		return false, false
	}
	st := vm.entryRaw(eCell, eOff)
	if st.Kind != value.KindObject || vm.readU32(st.Ref(), value.ObjCountOff) == 0 {
		return false, false
	}
	c, o := vm.heap.EntryAt(st.Ref(), 0)
	if fk := vm.elemAt(data, 0); !fk.IsString() || vm.readU32(c, o+value.PropNameOff) != fk.Ref() ||
		vm.readU32(c, o+value.PropFlagsOff)&(value.PropDeleted|value.PropPrivate) != value.PropPrivate {
		return false, false
	}
	ctx := vm.entryRaw(c, o)
	if !ctx.IsContext() {
		return false, false
	}
	num := func(i uint32) int64 { return int64(vm.elemAt(data, i).Number()) }
	size := int64(vm.heap.ContextLen(ctx.Ref()))
	i := num(2)
	if size != num(count) || i < 0 || i >= size {
		return false, false
	}
	f := vm.heap.ReadContextSlot(ctx.Ref(), uint16(i))
	if f.Kind != value.KindNumber {
		return false, false
	}
	bits := int64(f.Number())
	return bits&num(3) == num(4) && bits&num(5) != num(6), true
}
