package runtime

import (
	"github.com/samyfodil/warp/internal/value"
)

// The engine state V8's ValueSerializer and ValueDeserializer read and build directly
// (src/objects/value-serializer.cc), for the embedder's serializer.

// ViewInfo is what V8's JSArrayBufferView keeps of a TypedArray or DataView v: its buffer, its
// byte_offset and byte_length fields (both 0 for a length-tracking view, whose length is derived),
// whether it tracks its buffer's length, whether that buffer is resizable, and whether it is out of
// bounds or detached. ok is false for any other value.
func (vm *VM) ViewInfo(v value.Value) (buffer value.Value, byteOffset, byteLength uint32, tracking, resizable, outOfBounds, ok bool) {
	if !v.IsObjectLike() {
		return value.Undefined, 0, 0, false, false, false, false
	}
	if ta := vm.typedArrayParts(v.Ref()); ta != 0 {
		buffer = value.NewObject(vm.readU32(ta, value.TABufferOff))
		tracking = vm.readU32(ta, value.TAFlagsOff)&value.TALengthTracking != 0
		outOfBounds = vm.taOutOfBounds(ta)
		if !tracking && !outOfBounds {
			byteOffset = vm.readU32(ta, value.TAOffsetOff)
			byteLength = vm.taLength(ta) * taCodecs[vm.readU32(ta, value.TAKindOff)].width
		} else if tracking {
			byteOffset = vm.readU32(ta, value.TAOffsetOff)
		}
		if ab, detached := vm.taBufferCell(ta); !detached {
			resizable = vm.readU32(ab, value.ABFlagsOff)&value.ABResizable != 0
		}
		return buffer, byteOffset, byteLength, tracking, resizable, outOfBounds, true
	}
	if dv := vm.dataViewParts(v.Ref()); dv != 0 {
		buffer = value.NewObject(vm.readU32(dv, value.DVBufferOff))
		tracking = vm.readU32(dv, value.DVFlagsOff)&value.DVLengthTracking != 0
		n, oob := vm.dvByteLength(dv)
		byteOffset = vm.readU32(dv, value.DVOffsetOff)
		if !tracking {
			byteLength = n
		}
		if ab, detached := vm.dvBufferCell(dv); !detached {
			resizable = vm.readU32(ab, value.ABFlagsOff)&value.ABResizable != 0
		}
		return buffer, byteOffset, byteLength, tracking, resizable, oob, true
	}
	return value.Undefined, 0, 0, false, false, false, false
}

// ArrayBufferInfo is an ArrayBuffer's or SharedArrayBuffer's byteLength, maxByteLength, whether it
// is resizable (growable) and whether it is detached. ok is false for any other value.
func (vm *VM) ArrayBufferInfo(v value.Value) (byteLength, maxByteLength uint32, resizable, detached, ok bool) {
	if !v.IsObjectLike() {
		return 0, 0, false, false, false
	}
	ab := vm.arrayBufferParts(v.Ref())
	if ab == 0 {
		return 0, 0, false, false, false
	}
	flags := vm.readU32(ab, value.ABFlagsOff)
	if flags&value.ABDetached != 0 {
		return 0, 0, false, true, true
	}
	resizable = flags&value.ABResizable != 0
	byteLength = vm.abByteLen(ab)
	maxByteLength = byteLength
	if resizable {
		maxByteLength = vm.readU32(ab, value.ABMaxByteLenOff)
	}
	return byteLength, maxByteLength, resizable, false, true
}

// IsIntercepted reports whether v has named or indexed interceptors: V8's special API object, which
// the serializer writes as a host object.
func (vm *VM) IsIntercepted(v value.Value) bool { return v.IsObjectLike() && vm.isIntercepted(v.Ref()) }

// ArrayBufferDetachable is V8's ArrayBuffer::IsDetachable: an ArrayBuffer whose memory the engine
// owns and may hand on (not external, immutable or shared).
func (vm *VM) ArrayBufferDetachable(v value.Value) bool {
	if !v.IsObjectLike() {
		return false
	}
	ab := vm.arrayBufferParts(v.Ref())
	return ab != 0 && vm.readU32(ab, value.ABFlagsOff)&(value.ABExternal|value.ABImmutable|value.ABShared) == 0
}

// NewResizableArrayBuffer is a zeroed resizable ArrayBuffer of byteLength bytes, growable to
// maxByteLength.
func (vm *VM) NewResizableArrayBuffer(byteLength, maxByteLength uint32) (value.Value, error) {
	return vm.newArrayBufferEx(byteLength, maxByteLength, true)
}

// TransferArrayBuffer moves an ArrayBuffer's bytes into a fresh one of the same kind and detaches
// it (ArrayBuffer.prototype.transfer, which V8's serializer does as JSArrayBuffer::Detach).
func (vm *VM) TransferArrayBuffer(v value.Value) (value.Value, error) {
	return vm.arrayBufferTransfer(v, value.Undefined, true, false)
}

// NewView builds a view of buffer the realm's own constructor makes: the typed array named name
// ("Uint8Array", ...) or, for "DataView", a DataView; a length-tracking one when tracking, else
// length elements (bytes, for a DataView).
func (vm *VM) NewView(name string, buffer value.Value, byteOffset, length uint32, tracking bool) (value.Value, error) {
	ctor := value.Undefined
	if name == "DataView" {
		ctor = vm.dataViewCtor
	} else {
		for kind, c := range taCodecs {
			if c.name == name {
				ctor = value.NewFunction(vm.taCtors[kind])
				break
			}
		}
	}
	if !ctor.IsFunction() {
		return value.Undefined, vm.throwType("no view named " + name)
	}
	args := []value.Value{buffer, value.Number(float64(byteOffset))}
	if !tracking {
		args = append(args, value.Number(float64(length)))
	}
	return vm.Construct(ctor, args, ctor)
}

// TypedArrayElementSize is the bytes per element of the realm's typed array named name, 0 for none
// (Float16Array while its feature is off).
func (vm *VM) TypedArrayElementSize(name string) uint32 {
	if name == "Float16Array" && !vm.featureOn(FeatureFloat16Array) {
		return 0
	}
	for _, c := range taCodecs {
		if c.name == name {
			return c.width
		}
	}
	return 0
}

// RegExpParts is a RegExp's source, as its source getter escapes it, and its flags. ok is false
// for any other value.
func (vm *VM) RegExpParts(v value.Value) (source, flags string, ok bool) {
	cell, ok := vm.regExpInternal(v)
	if !ok {
		return "", "", false
	}
	return escapeRegExpSource(vm.strContentBE(vm.readU32(cell, value.ReSourceOff))), regExpFlagsString(vm.readU32(cell, value.ReFlagsOff)), true
}

// NewRegExp is a RegExp of the realm's, made as V8's JSRegExp::New makes one.
func (vm *VM) NewRegExp(source, flags string) (value.Value, error) {
	return vm.newRegExp(source, flags)
}

// ArrayHoley reports whether array v's elements were ever holey: V8's HOLEY elements kinds, which
// stay holey once a hole is made. Only an array of plain numbers answers this exactly; a mixed one
// reports true whatever its holes.
func (vm *VM) ArrayHoley(v value.Value) bool {
	if !v.IsObjectLike() {
		return false
	}
	elems := vm.arrayElements(v.Ref())
	if elems == 0 {
		return false
	}
	return vm.elemFmt(elems)&value.ElemFmtHoleyBit != 0
}

// ConstructError is V8's ErrorUtils::Construct for the realm's kind error ("Error", "TypeError",
// ...): message, unless undefined, and options' cause installed as the constructor installs them.
func (vm *VM) ConstructError(kind string, message, options value.Value) (value.Value, error) {
	if vm.errProtos[kind] == 0 {
		return value.Undefined, vm.throwType("no error named " + kind)
	}
	return vm.errorCtorBody(kind, value.Undefined, []value.Value{message, options}, traceSkip{})
}

// SetFormattedStack is V8's ErrorUtils::SetFormattedStack: the error's stack reads as stack.
func (vm *VM) SetFormattedStack(err, stack value.Value) error {
	_, e := hostCapturedStackSet(vm, err, []value.Value{stack})
	return e
}

// NewMap and NewSet are empty collections of the realm's.
func (vm *VM) NewMap() (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if vm.mapProto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.mapProto)
	}
	table, err := vm.newHashTable(value.TagMapTable, htInitCap, htInitCap, mapStride)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(obj.Ref(), table)
	return obj, nil
}

func (vm *VM) NewSet() (value.Value, error) { return vm.newSetObject() }

// MapSet and SetAdd add to a Map or Set as its internal table does, running no JS.
func (vm *VM) MapSet(m, k, v value.Value) error {
	_, err := mapPrototypeSetFn(vm, m, []value.Value{k, v})
	return err
}

func (vm *VM) SetAdd(s, v value.Value) error {
	_, err := setPrototypeAddFn(vm, s, []value.Value{v})
	return err
}

// ToObject is ToObject(v): a primitive boxed in the realm's wrapper, an object itself.
func (vm *VM) ToObject(v value.Value) (value.Value, error) { return vm.toObject(v) }

// OwnDataProperty is o's own property key as V8's GetOwnPropertyDescriptor reports it: found, and
// when a data property its value; a proxy's comes from its trap.
func (vm *VM) OwnDataProperty(o, key value.Value) (v value.Value, isData, found bool, err error) {
	if !o.IsObjectLike() {
		return value.Undefined, false, false, nil
	}
	keyRef, err := vm.propKeyOf(key)
	if err != nil {
		return value.Undefined, false, false, err
	}
	var desc value.Value
	if t, h, ok := vm.proxyParts(o.Ref()); ok {
		desc, err = vm.proxyGetOwnProperty(t, h, keyRef)
	} else {
		desc, err = vm.targetOwnDescriptor(o.Ref(), keyRef)
	}
	if err != nil || desc == value.Undefined {
		return value.Undefined, false, false, err
	}
	defer vm.releaseRoots(vm.holdRoots(desc))
	if isData, err = vm.HasProperty(desc, "writable"); err != nil || !isData {
		return value.Undefined, false, true, err
	}
	v, err = vm.GetProperty(desc, "value")
	return v, true, true, err
}
