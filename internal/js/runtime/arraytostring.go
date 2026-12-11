package runtime

import "github.com/samyfodil/warp/internal/value"

// Converting an Array inline. V8's builtins convert a value to a primitive in their own code (Torque's
// ToString_Inline, NonPrimitiveToPrimitive_Default and _String) wherever the language or a builtin
// written in Torque or CSA asks: `+`, `==`, a template literal, String(), a property key read, most
// String.prototype and RegExp methods. There a plain Array is joined with "," in place
// (Cast<JSArrayForFastToString>, ArrayPrototypeToString_Inline), so neither Array.prototype.toString
// nor join runs as a call, and neither shows a frame in a stack trace. A builtin written in C++
// (Object::ToString: `in`, a keyed store, delete, Error(), JSON, Intl, String.prototype.lastIndexOf)
// and every conversion with the number hint run the ordinary conversion, both frames shown.
// toPrimitiveInline, toStringInline and toStringValueInline are the first kind; toPrimitiveErr,
// toStringErr and toStringValue the second.
//
// The cast holds for an Array whose [[Prototype]] is the running realm's %Array.prototype%, with no
// own property but its elements and length, while no named property of that realm's
// %Array.prototype% or %Object.prototype% was ever added, written, redefined or deleted, and neither
// was made non-extensible or given a new prototype (V8's INITIAL_ARRAY_PROTOTYPE_VALIDITY_CELL). Then
// @@toPrimitive is absent, valueOf is %Object.prototype.valueOf%, and toString and join are the
// intrinsics, so the join is the conversion. An index property of either prototype is an element in
// V8 and leaves the cell valid.
//
// forOfAnchor.arrayChainPatched is that cell, one per realm. Both prototypes are value.ObjWatched, so
// every write to them reaches Go, where noteArrayChainKey and noteArrayChainObject trip it for good.
// Non-extensibility is read from the prototypes themselves: it cannot be undone, and the lock kernels
// set it without Go.

// noteArrayChainObject trips the array ToString cell of the realm whose %Array.prototype% or
// %Object.prototype% objRef is: it is getting a new prototype.
func (vm *VM) noteArrayChainObject(objRef uint32) {
	for i := range vm.forOfAnchors {
		if an := &vm.forOfAnchors[i]; objRef == an.arrayProto || objRef == an.objectProto {
			an.arrayChainPatched = true
		}
	}
}

// noteArrayChainKey is noteArrayChainObject for a write of objRef's own property keyRef, unless keyRef
// is an array index.
func (vm *VM) noteArrayChainKey(objRef, keyRef uint32) {
	for i := range vm.forOfAnchors {
		an := &vm.forOfAnchors[i]
		if an.arrayChainPatched || objRef != an.arrayProto && objRef != an.objectProto {
			continue
		}
		if !vm.isSymbolKey(keyRef) {
			if _, ok := canonicalIndexString(vm.keyIndexName(keyRef)); ok {
				return
			}
		}
		an.arrayChainPatched = true
	}
}

// inlineJoinable reports whether v is an Array a builtin of the running realm converts inline.
func (vm *VM) inlineJoinable(v value.Value) bool {
	if v.Kind != value.KindObject || vm.arrayProto == 0 {
		return false
	}
	o := v.Ref()
	if vm.readU32(o, value.ObjProtoOff) != vm.arrayProto {
		return false
	}
	if cell, _ := vm.arrayInternal(o); cell == 0 {
		return false
	}
	if vm.readU32(o, value.ObjCountOff) != 0 && !vm.onlyIndexEntries(o) {
		return false
	}
	for i := range vm.forOfAnchors {
		if an := &vm.forOfAnchors[i]; an.arrayProto == vm.arrayProto {
			locked := (vm.readU32(an.arrayProto, value.ObjFlagsOff) | vm.readU32(an.objectProto, value.ObjFlagsOff)) & value.ObjNonExtensible
			return !an.arrayChainPatched && locked == 0
		}
	}
	return false
}

// onlyIndexEntries reports whether every own entry of objRef is keyed by an array index: an index
// evicted to a named entry (an accessor, a sparse tail) is an element in V8.
func (vm *VM) onlyIndexEntries(objRef uint32) bool {
	only := true
	vm.heap.ForEachEntry(objRef, func(_ uint32, _ int, keyRef uint32) bool {
		if vm.isSymbolKey(keyRef) {
			only = false
		} else if _, ok := canonicalIndexString(vm.keyIndexName(keyRef)); !ok {
			only = false
		}
		return only
	})
	return only
}

// joinInline is the inline conversion of an inlineJoinable Array: its elements joined with ",". It is
// the activation the hidden Array.prototype.toString call was (callHost): charged to the call stack
// when nested, so a deep nesting ends in a RangeError as V8's stack check ends it, and with collection
// held off while arrayJoin's Go locals are live.
func (vm *VM) joinInline(v value.Value) (value.Value, error) {
	ha, err := vm.enterHostActivation()
	if err != nil {
		return value.Undefined, err
	}
	vm.hostCallDepth++
	s, err := vm.joinElements(v)
	vm.hostCallDepth--
	vm.leaveHostActivation(ha)
	return s, err
}

func (vm *VM) joinElements(v value.Value) (value.Value, error) {
	objRef, length, err := vm.seqLen(v)
	if err != nil {
		return value.Undefined, err
	}
	return vm.arrayJoin(objRef, length, ",")
}

// toPrimitiveInline is ToPrimitive(v, hint) as a builtin runs it inline, for the default or string
// hint.
func (vm *VM) toPrimitiveInline(v value.Value, hint string) (value.Value, error) {
	if vm.inlineJoinable(v) {
		return vm.joinInline(v)
	}
	return vm.toPrimitiveErr(v, hint)
}

// propKeyOfInline is propKeyOf with ToPropertyKey run inline.
func (vm *VM) propKeyOfInline(k value.Value) (uint32, error) {
	if vm.inlineJoinable(k) {
		s, err := vm.joinInline(k)
		if err != nil {
			return 0, err
		}
		k = s
	}
	return vm.propKeyOf(k)
}

// toStringInline is ToString(v) as a builtin runs it inline.
func (vm *VM) toStringInline(v value.Value) (string, error) {
	if !vm.inlineJoinable(v) {
		return vm.toStringErr(v)
	}
	s, err := vm.joinInline(v)
	if err != nil {
		return "", err
	}
	return vm.toString(s), nil
}

// toStringValueInline is toStringValue as a builtin runs it inline.
func (vm *VM) toStringValueInline(v value.Value) (value.Value, error) {
	if vm.inlineJoinable(v) {
		return vm.joinInline(v)
	}
	return vm.toStringValue(v)
}
