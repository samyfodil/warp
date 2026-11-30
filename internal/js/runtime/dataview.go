package runtime

// DataView: a kind-agnostic window onto an ArrayBuffer with an explicit per-access byte offset and
// endianness. Reuses the ArrayBuffer cell and the shared element codec (readBits/writeBits/
// decodeElem/taEncode).

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// dvTypes maps each DataView get/set<Type> method to an element kind. No Uint8Clamped — DataView has none.
var dvTypes = []struct {
	name string
	kind uint32
}{
	{"Int8", value.TAInt8}, {"Uint8", value.TAUint8},
	{"Int16", value.TAInt16}, {"Uint16", value.TAUint16},
	{"Int32", value.TAInt32}, {"Uint32", value.TAUint32},
	{"Float32", value.TAFloat32}, {"Float64", value.TAFloat64}, {"Float16", value.TAFloat16},
	{"BigInt64", value.TABigInt64}, {"BigUint64", value.TABigUint64},
}

// dataViewParts returns the TagDataView internal cell of objRef, or 0 if it is not a DataView.
func (vm *VM) dataViewParts(objRef uint32) uint32 {
	if cell := vm.objInternal(objRef); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagDataView {
		return cell
	}
	return 0
}

// dvBufferCell returns the DataView's backing ArrayBuffer cell and whether it is detached.
func (vm *VM) dvBufferCell(dvCell uint32) (abCell uint32, detached bool) {
	abCell = vm.objInternal(vm.readU32(dvCell, value.DVBufferOff))
	if abCell == 0 {
		return 0, true
	}
	return abCell, vm.readU32(abCell, value.ABFlagsOff)&value.ABDetached != 0
}

func hostDataViewCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() { // NewTarget undefined → called without `new`
		return value.Undefined, vm.throwType("Constructor DataView requires 'new'")
	}
	bufV := arg(args, 0)
	if !bufV.IsObjectLike() || vm.arrayBufferParts(bufV.Ref()) == 0 {
		return value.Undefined, vm.throwType("First argument to DataView constructor must be an ArrayBuffer")
	}
	offArg := arg(args, 1)
	offset, err := vm.toIndexOr(offArg, func(int64) error { return vm.invalidOffset(offArg) }) // before the detach/bounds checks
	if err != nil {
		return value.Undefined, err
	}
	ab := vm.arrayBufferParts(bufV.Ref())
	if vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0 {
		return value.Undefined, vm.throwType("Cannot construct a DataView on a detached buffer")
	}
	bufLen := int64(vm.abByteLen(ab))
	if offset > bufLen {
		return value.Undefined, vm.invalidOffset(offArg)
	}
	// No explicit length over a resizable buffer → a length-tracking view (byteLength derived live).
	viewLen, lengthTracking := bufLen-offset, false
	if arg(args, 2) != value.Undefined {
		lenArg := arg(args, 2)
		invalid := func(int64) error { return vm.throwRange("Invalid DataView length " + vm.NoSideEffectsToString(lenArg)) }
		viewLen, err = vm.toIndexOr(lenArg, invalid)
		if err != nil {
			return value.Undefined, err
		}
		if offset+viewLen > bufLen {
			return value.Undefined, invalid(viewLen)
		}
	} else if vm.readU32(ab, value.ABFlagsOff)&value.ABResizable != 0 {
		lengthTracking, viewLen = true, 0
	}
	// OrdinaryCreateFromConstructor AFTER the offset/length checks (self-this) — a throwing/resizing
	// newTarget.prototype getter is observed only here, not before the initial-length validation above.
	obj, err := vm.ordinaryCreateSized(vm.hostNewTarget, vm.dataViewCtor, value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	// Re-check detached: the prototype getter may have detached the buffer since the checks above.
	if vm.readU32(ab, value.ABFlagsOff)&value.ABDetached != 0 {
		return value.Undefined, vm.throwType("Cannot construct a DataView on a detached buffer")
	}
	// Re-validate offset/length against the CURRENT length: the prototype getter may have resized the
	// buffer (spec steps 12-14 re-read ArrayBufferByteLength and re-check offset, and offset+viewLen for
	// an explicit byteLength). A length-tracking view (auto length) only re-checks the offset.
	if bufLen = int64(vm.abByteLen(ab)); offset > bufLen {
		return value.Undefined, vm.invalidOffset(offArg)
	}
	if arg(args, 2) != value.Undefined && offset+viewLen > bufLen {
		return value.Undefined, vm.throwRange("Invalid DataView length")
	}
	cell, err := vm.mem.Alloc(value.TagDataView, value.DVBodySize)
	if err != nil {
		return value.Undefined, err
	}
	c := uint32(cell)
	vm.writeU32(c, value.DVOffsetOff, uint32(offset))
	vm.writeU32(c, value.DVLengthOff, uint32(viewLen))
	vm.writeU32(c, value.DVBufferOff, bufV.Ref())
	if lengthTracking {
		vm.writeU32(c, value.DVFlagsOff, value.DVLengthTracking)
	}
	vm.setObjInternal(obj.Ref(), c)
	return obj, nil
}

// dvByteLength computes a DataView's CURRENT byteLength. outOfBounds is true when the backing buffer is
// detached or has shrunk below the view's extent (a fixed-length view) or below its offset (tracking).
func (vm *VM) dvByteLength(dvCell uint32) (length uint32, outOfBounds bool) {
	ab, detached := vm.dvBufferCell(dvCell)
	if detached {
		return 0, true
	}
	off := vm.readU32(dvCell, value.DVOffsetOff)
	bufLen := vm.abByteLen(ab)
	if vm.readU32(dvCell, value.DVFlagsOff)&value.DVLengthTracking != 0 {
		if off > bufLen {
			return 0, true
		}
		return bufLen - off, false
	}
	stored := vm.readU32(dvCell, value.DVLengthOff)
	if off+stored > bufLen {
		return 0, true
	}
	return stored, false
}

func (vm *VM) thisDataView(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if dv := vm.dataViewParts(this.Ref()); dv != 0 {
			return dv, nil
		}
	}
	return 0, vm.throwType(method + " called on a non-DataView")
}

func hostDVbuffer(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	dv, err := vm.thisDataView(this, "get DataView.prototype.buffer")
	if err != nil {
		return value.Undefined, err
	}
	return value.NewObject(vm.readU32(dv, value.DVBufferOff)), nil
}

func hostDVbyteLength(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	dv, err := vm.thisDataView(this, "get DataView.prototype.byteLength")
	if err != nil {
		return value.Undefined, err
	}
	viewLen, oob := vm.dvByteLength(dv)
	if oob {
		return value.Undefined, vm.throwType("Cannot perform get DataView.prototype.byteLength on a detached or out-of-bounds ArrayBuffer")
	}
	return value.Number(float64(viewLen)), nil
}

func hostDVbyteOffset(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	dv, err := vm.thisDataView(this, "get DataView.prototype.byteOffset")
	if err != nil {
		return value.Undefined, err
	}
	if _, oob := vm.dvByteLength(dv); oob {
		return value.Undefined, vm.throwType("Cannot perform get DataView.prototype.byteOffset on a detached or out-of-bounds ArrayBuffer")
	}
	return value.Number(float64(vm.readU32(dv, value.DVOffsetOff))), nil
}

// dvElemBytes returns the live byte slice [byteOffset+requestIndex, +width) of dv's backing buffer.
func (vm *VM) dvElemBytes(abCell, dvCell, requestIndex, width uint32) []byte {
	off := int(vm.readU32(dvCell, value.DVOffsetOff)) + int(requestIndex)
	return vm.abData(abCell)[off : off+int(width)]
}

// getViewValue (GetViewValue): read a `kind` element at the request byte index with the given endianness.
func (vm *VM) getViewValue(dv uint32, requestIndex int64, kind uint32, littleEndian bool) (value.Value, error) {
	width := taCodecs[kind].width
	ab, detached := vm.dvBufferCell(dv)
	if detached {
		return value.Undefined, vm.throwType("Cannot perform DataView read on a detached buffer")
	}
	viewLen, oob := vm.dvByteLength(dv)
	if oob {
		return value.Undefined, vm.throwType("DataView is out of bounds")
	}
	if requestIndex+int64(width) > int64(viewLen) {
		return value.Undefined, vm.throwRange("Offset is outside the bounds of the DataView")
	}
	b := vm.dvElemBytes(ab, dv, uint32(requestIndex), width)
	return vm.decodeElem(kind, readBits(b, width, littleEndian))
}

// setViewValue (SetViewValue): convert v FIRST (may run user code that detaches), then write at the
// request index with the given endianness.
func (vm *VM) setViewValue(dv uint32, requestIndex int64, kind uint32, littleEndian bool, v value.Value) error {
	width := taCodecs[kind].width
	var bits uint64
	if taCodecs[kind].bigint {
		bv, err := vm.toBigIntElement(v)
		if err != nil {
			return err
		}
		bits = bigIntLow64(vm.bigIntOf(bv))
	} else {
		f, err := vm.toNumberErr(v)
		if err != nil {
			return err
		}
		bits = taEncode(kind, f)
	}
	ab, detached := vm.dvBufferCell(dv)
	if detached {
		return vm.throwType("Cannot perform DataView write on a detached buffer")
	}
	viewLen, oob := vm.dvByteLength(dv)
	if oob {
		return vm.throwType("DataView is out of bounds")
	}
	if requestIndex+int64(width) > int64(viewLen) {
		return vm.throwRange("Offset is outside the bounds of the DataView")
	}
	writeBits(vm.dvElemBytes(ab, dv, uint32(requestIndex), width), width, littleEndian, bits)
	return nil
}

// dvMethod is DataView's get or set method name of element kind.
func dvMethod(kind uint32, set bool) string {
	verb := "get"
	if set {
		verb = "set"
	}
	for _, t := range dvTypes {
		if t.kind == kind {
			return "DataView.prototype." + verb + t.name
		}
	}
	return "DataView.prototype." + verb
}

// dvGet is get<Type>(byteOffset, littleEndian?). A 1-byte type ignores the endianness argument.
func (vm *VM) dvGet(kind uint32, this value.Value, args []value.Value) (value.Value, error) {
	dv, err := vm.thisDataView(this, dvMethod(kind, false))
	if err != nil {
		return value.Undefined, err
	}
	idx, err := vm.toIndexOr(arg(args, 0), vm.rangeFail("Offset is outside the bounds of the DataView"))
	if err != nil {
		return value.Undefined, err
	}
	littleEndian := taCodecs[kind].width != 1 && vm.toBoolean(arg(args, 1))
	return vm.getViewValue(dv, idx, kind, littleEndian)
}

// dvSet is set<Type>(byteOffset, value, littleEndian?).
func (vm *VM) dvSet(kind uint32, this value.Value, args []value.Value) (value.Value, error) {
	method := dvMethod(kind, true)
	dv, err := vm.thisDataView(this, method)
	if err != nil {
		return value.Undefined, err
	}
	if ab, _ := vm.dvBufferCell(dv); ab != 0 && vm.readU32(ab, value.ABFlagsOff)&value.ABImmutable != 0 {
		return value.Undefined, vm.throwType(method + " on a DataView backed by an immutable ArrayBuffer")
	}
	idx, err := vm.toIndexOr(arg(args, 0), vm.rangeFail("Offset is outside the bounds of the DataView"))
	if err != nil {
		return value.Undefined, err
	}
	littleEndian := taCodecs[kind].width != 1 && vm.toBoolean(arg(args, 2))
	if err := vm.setViewValue(dv, idx, kind, littleEndian, arg(args, 1)); err != nil {
		return value.Undefined, err
	}
	return value.Undefined, nil
}

// installDataView wires DataView (constructor + prototype: buffer/byteLength/byteOffset getters, the 20
// get/set<Type> methods, @@toStringTag). Called from InstallBuiltins after the ArrayBuffer machinery.
func (vm *VM) installDataView() error {
	dvProto, err := vm.newObject()
	if err != nil {
		return err
	}
	vm.dataViewProto = dvProto.Ref()
	dvCtor, err := vm.installCtor("DataView", dvProto, hostDataViewCtor, nil)
	if err != nil {
		return err
	}
	vm.markSelfCreatesThis(dvCtor) // offset/length checks precede OrdinaryCreateFromConstructor (self-this)
	vm.dataViewCtor = dvCtor
	for name, getter := range map[string]HostFunc{
		"buffer": dataViewPrototypeGetBufferFn, "byteLength": dataViewPrototypeGetByteLengthFn, "byteOffset": dataViewPrototypeGetByteOffsetFn,
	} {
		if err := vm.installGetter(dvProto.Ref(), name, getter); err != nil {
			return err
		}
	}
	methods := map[string]HostFunc{}
	lengths := map[string]int{}
	for _, t := range dvTypes {
		get, set := "get"+t.name, "set"+t.name
		methods[get] = dvKernels[get]
		methods[set] = dvKernels[set]
		lengths[get] = 1
		lengths[set] = 2
	}
	if err := vm.defineMethods(dvProto, methods); err != nil {
		return err
	}
	if err := vm.setMethodLengths(dvProto.Ref(), lengths); err != nil {
		return err
	}
	return vm.setToStringTag(dvProto.Ref(), "DataView")
}

// dvKernels are DataView's get and set methods by name.
var dvKernels = map[string]HostFunc{
	"getInt8": dataViewPrototypeGetInt8Fn, "setInt8": dataViewPrototypeSetInt8Fn,
	"getUint8": dataViewPrototypeGetUint8Fn, "setUint8": dataViewPrototypeSetUint8Fn,
	"getInt16": dataViewPrototypeGetInt16Fn, "setInt16": dataViewPrototypeSetInt16Fn,
	"getUint16": dataViewPrototypeGetUint16Fn, "setUint16": dataViewPrototypeSetUint16Fn,
	"getInt32": dataViewPrototypeGetInt32Fn, "setInt32": dataViewPrototypeSetInt32Fn,
	"getUint32": dataViewPrototypeGetUint32Fn, "setUint32": dataViewPrototypeSetUint32Fn,
	"getFloat32": dataViewPrototypeGetFloat32Fn, "setFloat32": dataViewPrototypeSetFloat32Fn,
	"getFloat64": dataViewPrototypeGetFloat64Fn, "setFloat64": dataViewPrototypeSetFloat64Fn,
	"getFloat16": dataViewPrototypeGetFloat16Fn, "setFloat16": dataViewPrototypeSetFloat16Fn,
	"getBigInt64": dataViewPrototypeGetBigInt64Fn, "setBigInt64": dataViewPrototypeSetBigInt64Fn,
	"getBigUint64": dataViewPrototypeGetBigUint64Fn, "setBigUint64": dataViewPrototypeSetBigUint64Fn,
}
