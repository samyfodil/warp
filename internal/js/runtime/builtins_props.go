package runtime

// Property-descriptor reflection built-ins: Object.defineProperty / defineProperties /
// getOwnPropertyDescriptor / getOwnPropertyNames / create / setPrototypeOf. These read and write
// the per-property attribute flags (value.PropWritable|Enumerable|Configurable) in the property
// entry, so they and `delete` agree on a property's state. A descriptor is an ordinary mem object.

import "github.com/samyfodil/warp/internal/value"

// throwType returns a thrown TypeError carrying msg.
func (vm *VM) throwType(msg string) error {
	return &ThrownError{Value: mustError(vm, "TypeError", msg)}
}

// incompatibleReceiver is V8's kIncompatibleMethodReceiver, a builtin's brand check failing on recv:
// method is the name V8 gives it there ("Map.prototype.get", "get DataView.prototype.buffer").
func (vm *VM) incompatibleReceiver(method string, recv value.Value) error {
	return vm.throwType("Method " + method + " called on incompatible receiver " + vm.NoSideEffectsToString(recv))
}

// notGeneric is V8's kNotGeneric, a primitive wrapper's method on another receiver: "<method>
// requires that 'this' be a <kind>".
func (vm *VM) notGeneric(method, kind string) error {
	return vm.throwType(method + " requires that 'this' be a " + kind)
}

// descGet reads property name off a descriptor object, following the prototype chain (the spec
// uses HasProperty/Get), returning whether it is present and its value.
func (vm *VM) descGet(desc value.Value, name string) (bool, value.Value) {
	kr, err := vm.internPropKey(name)
	if err != nil {
		return false, value.Undefined
	}
	v, ok := vm.getProp(desc.Ref(), kr)
	return ok, v
}

// descGetErr is the fallible field read for ToPropertyDescriptor on a user descriptor: HasProperty
// then [[Get]] (so an inherited field is seen and an accessor field invokes its getter, which may
// throw). Use it — not descGet, which reads a raw own slot — wherever the descriptor is user-supplied.
func (vm *VM) descGetErr(desc value.Value, name string) (present bool, v value.Value, err error) {
	kr, err := vm.internPropKey(name)
	if err != nil {
		return false, value.Undefined, err
	}
	has, err := vm.hasPropertyRef(desc.Ref(), kr, name)
	if err != nil || !has {
		return false, value.Undefined, err
	}
	v, err = vm.readMember(desc, desc.Ref(), kr)
	return true, v, err
}

// applyAttr folds a descriptor's boolean attribute `name` into flags at `bit`: present-and-truthy
// sets it, present-and-falsy clears it, absent leaves it (so a redefine preserves omitted
// attributes, and a fresh define keeps the all-false starting flags).
func (vm *VM) applyAttr(desc value.Value, name string, flags, bit uint32) uint32 {
	if has, v := vm.descGet(desc, name); has {
		if vm.toBoolean(v) {
			flags |= bit
		} else {
			flags &^= bit
		}
	}
	return flags
}

// applyAttrBool folds an already-read descriptor attribute into flags (present-and-truthy sets,
// present-and-falsy clears, absent leaves) — the no-re-read form of applyAttr, used when the field
// was already obtained by ToPropertyDescriptor (so a getter is not invoked a second time).
func applyAttrBool(present, truthy bool, flags, bit uint32) uint32 {
	if !present {
		return flags
	}
	if truthy {
		return flags | bit
	}
	return flags &^ bit
}

// makeDescriptor builds a fresh { value, writable, enumerable, configurable } object from a
// value and its attribute flags — the result of getOwnPropertyDescriptor.
func (vm *VM) makeDescriptor(val value.Value, flags uint32) (value.Value, error) {
	return vm.newResult(value.ResultDataDesc, val, value.Bool(flags&value.PropWritable != 0), value.Bool(flags&value.PropEnumerable != 0), value.Bool(flags&value.PropConfigurable != 0))
}

// descFields is a parsed Object.defineProperty descriptor: which attributes the descriptor object
// actually carried (the has* bits) and their coerced values — enough to run the spec's
// ValidateAndApplyPropertyDescriptor against an existing property.
type descFields struct {
	hasValue, hasWritable, hasGet, hasSet, hasEnum, hasConfig bool
	value, getter, setter                                     value.Value
	writable, enumerable, configurable                        bool
}

// toDescFields is ToPropertyDescriptor (6.2.6.5): reject a non-object Attributes, then read the
// fields it carries via HasProperty + [[Get]] (inherited fields count, getters run, a proxy
// descriptor goes through its traps) in the spec's observable order (enumerable, configurable,
// value, writable, get, set), then the two coherence checks.
//
// It is separate from [[DefineOwnProperty]] because both orderings are observable:
// Object.defineProperty runs ToPropertyKey first (20.1.2.4 steps 2-3), and
// Object.defineProperties converts every descriptor before defining any (20.1.2.3.1 step 4.b.ii),
// so an invalid descriptor cannot leave the target half-mutated.
func (vm *VM) toDescFields(desc value.Value) (descFields, error) {
	if !desc.IsObjectLike() {
		return descFields{}, vm.throwType("Property description must be an object")
	}
	hasEnum, ev, err := vm.descGetErr(desc, "enumerable")
	if err != nil {
		return descFields{}, err
	}
	hasConfig, cv, err := vm.descGetErr(desc, "configurable")
	if err != nil {
		return descFields{}, err
	}
	hasValue, dv, err := vm.descGetErr(desc, "value")
	if err != nil {
		return descFields{}, err
	}
	hasWritable, wv, err := vm.descGetErr(desc, "writable")
	if err != nil {
		return descFields{}, err
	}
	hasGet, getV, err := vm.descGetErr(desc, "get")
	if err != nil {
		return descFields{}, err
	}
	hasSet, setV, err := vm.descGetErr(desc, "set")
	if err != nil {
		return descFields{}, err
	}
	if (hasGet || hasSet) && (hasValue || hasWritable) {
		return descFields{}, vm.throwType("Invalid property descriptor: cannot specify both accessors and a value/writable")
	}
	if hasGet && getV != value.Undefined && !getV.IsFunction() {
		return descFields{}, vm.throwType("Getter must be a function")
	}
	if hasSet && setV != value.Undefined && !setV.IsFunction() {
		return descFields{}, vm.throwType("Setter must be a function")
	}
	return descFields{
		hasValue: hasValue, hasWritable: hasWritable, hasGet: hasGet, hasSet: hasSet, hasEnum: hasEnum, hasConfig: hasConfig,
		value: dv, getter: getV, setter: setV,
		writable: vm.toBoolean(wv), enumerable: vm.toBoolean(ev), configurable: vm.toBoolean(cv),
	}, nil
}

// fromDescFields is FromPropertyDescriptor (6.2.6.4): a fresh plain object carrying only the fields
// the record has, in the spec's order (value, writable, get, set, enumerable, configurable). The
// attribute fields are Booleans (the record stores them ToBoolean'd). Needed only where a converted
// descriptor goes back to user code, i.e. a proxy trap.
func (vm *VM) fromDescFields(d descFields) (value.Value, error) {
	out, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	for _, f := range []struct {
		present bool
		name    string
		v       value.Value
	}{
		{d.hasValue, "value", d.value},
		{d.hasWritable, "writable", value.Bool(d.writable)},
		{d.hasGet, "get", d.getter},
		{d.hasSet, "set", d.setter},
		{d.hasEnum, "enumerable", value.Bool(d.enumerable)},
		{d.hasConfig, "configurable", value.Bool(d.configurable)},
	} {
		if !f.present {
			continue
		}
		if err := vm.SetProperty(out, f.name, f.v); err != nil {
			return value.Undefined, err
		}
	}
	return out, nil
}

// validateRedefine enforces ValidateAndApplyPropertyDescriptor's reject rules for redefining an
// existing own property whose [[Configurable]] is false: it may not become configurable, flip
// enumerable, switch between data and accessor, and a non-writable data property may not become
// writable or change value; a non-configurable accessor may not change get/set. Any such redefine
// is a TypeError. Otherwise it returns nil (the not-found extensibility check lives in the
// defineOwnProp/defineAccessor install seam).
func (vm *VM) validateRedefine(objRef, keyRef uint32, d descFields) error {
	eCell, eOff, curFlags, found := vm.ownEntry(objRef, keyRef)
	if !found {
		// A String exotic object's "length" and indexed own properties live in [[StringData]], not the
		// entry chain, so the lookup above cannot see them; StringGetOwnProperty reports each as
		// non-configurable and non-writable, the indexes alone enumerable. The same reject rules apply.
		if cur, isStrOwn := vm.boxedStringOwnValue(objRef, keyRef); isStrOwn {
			reject := func() error { return vm.throwType("Cannot redefine property: " + vm.keyName(keyRef)) }
			switch {
			case d.hasConfig && d.configurable, // can't become configurable
				d.hasEnum && d.enumerable != (keyRef != vm.lengthKeyRef()),
				d.hasGet || d.hasSet, // can't turn a data property into an accessor
				d.hasWritable && d.writable,
				d.hasValue && !vm.sameValue(d.value, cur):
				return reject()
			}
		}
		return nil
	}
	if curFlags&value.PropConfigurable != 0 {
		return nil
	}
	reject := func() error { return vm.throwType("Cannot redefine property: " + vm.keyName(keyRef)) }
	if d.hasConfig && d.configurable {
		return reject()
	}
	if d.hasEnum && d.enumerable != (curFlags&value.PropEnumerable != 0) {
		return reject()
	}
	descIsData := d.hasValue || d.hasWritable
	descIsAccessor := d.hasGet || d.hasSet
	if !descIsData && !descIsAccessor {
		return nil // a generic descriptor (only enumerable/configurable) — already checked above
	}
	legacy := vm.legacyEntry(eCell, eOff, curFlags) // reads as non-writable data
	curIsData := curFlags&value.PropAccessor == 0 || legacy
	if descIsData != curIsData {
		return reject() // changing data <-> accessor on a non-configurable property
	}
	if curIsData {
		if curFlags&value.PropWritable == 0 { // non-writable data: writable and value are locked
			if d.hasWritable && d.writable {
				return reject()
			}
			if d.hasValue {
				cur := vm.entryValue(eCell, eOff)
				if legacy {
					v, err := vm.legacyValue(objRef, eCell, eOff)
					if err != nil {
						return err
					}
					cur = v
				}
				if !vm.sameValue(d.value, cur) {
					return reject()
				}
			}
		}
		return nil
	}
	acc := vm.entryPayload(eCell, eOff)
	if d.hasGet && !vm.sameValue(d.getter, vm.accessorGetter(acc)) { // non-configurable accessor: get/set locked
		return reject()
	}
	if d.hasSet && !vm.sameValue(d.setter, vm.accessorSetter(acc)) {
		return reject()
	}
	return nil
}

// hostObjectDefineProperty implements Object.defineProperty(O, P, Attributes): install or
// redefine a data property of O from the descriptor, returning O.
func hostObjectDefineProperty(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return value.Undefined, vm.throwType("Object.defineProperty called on non-object")
	}
	// ToPropertyKey precedes ToPropertyDescriptor (20.1.2.4 steps 2-3), and both halves are observable:
	// a key whose toString throws must surface its own error rather than the descriptor's, so the
	// descriptor check lives inside defineFromDesc.
	keyRef, name, err := vm.propKeyArg(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	// Shared with Reflect.defineProperty: an invalid descriptor throws (err); a rejected define returns
	// ok=false, which Object.defineProperty turns into a TypeError (Reflect would return false).
	ok, err := vm.defineFromDesc(o.Ref(), keyRef, name, arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return value.Undefined, vm.defineFailure(o.Ref(), keyRef)
	}
	return o, nil
}

// hostObjectDefineProperties implements Object.defineProperty for each own enumerable key of a
// properties object: Object.defineProperties(O, Properties).
func hostObjectDefineProperties(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return value.Undefined, vm.throwType("Object.defineProperties called on non-object")
	}
	props, err := vm.toObject(arg(args, 1)) // ToObject(Properties): a primitive boxes (no own enumerable
	if err != nil {                         // keys → no-op), null/undefined throw TypeError
		return value.Undefined, err
	}
	keys, err := vm.allOwnKeys(props.Ref()) // [[OwnPropertyKeys]]: array/string indices, names, symbols (proxy-aware)
	if err != nil {
		return value.Undefined, err
	}
	// COLLECT pass (20.1.2.3.1 step 4): per key, Get the descriptor source and immediately convert it
	// with ToPropertyDescriptor (step 4.b.ii). Both belong before any define, otherwise a later
	// descriptor's conversion could throw after an earlier property was installed.
	type keyDesc struct {
		keyRef uint32
		name   string
		desc   descFields
	}
	var pending []keyDesc
	for _, k := range keys {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		desc, derr := hostGetOwnPropertyDescriptor(vm, value.Undefined, []value.Value{props, k}) // [[GetOwnProperty]]
		if derr != nil {
			return value.Undefined, derr
		}
		if desc == value.Undefined {
			continue
		}
		en, eerr := vm.getMember(desc.Ref(), "enumerable")
		if eerr != nil {
			return value.Undefined, eerr
		}
		if !vm.toBoolean(en) {
			continue
		}
		keyRef, name, kerr := vm.propKeyArg(k) // k already IS a property key: a String passes through, a Symbol keys by ref
		if kerr != nil {
			return value.Undefined, kerr
		}
		descSrc, serr := vm.readMember(props, props.Ref(), keyRef) // Get(props, key) — invokes an accessor
		if serr != nil {
			return value.Undefined, serr
		}
		d, derr := vm.toDescFields(descSrc) // ToPropertyDescriptor, still in the collect pass
		if derr != nil {
			return value.Undefined, derr
		}
		pending = append(pending, keyDesc{keyRef, name, d})
	}
	// APPLY pass (step 5): DefinePropertyOrThrow for each collected record. Nothing here reads the
	// Properties object again, so no user code runs between the defines.
	for _, p := range pending {
		if err := vm.poll(); err != nil {
			return value.Undefined, err
		}
		ok, derr := vm.defineFromFields(o.Ref(), p.keyRef, p.name, p.desc)
		if derr != nil {
			return value.Undefined, derr
		}
		if !ok {
			return value.Undefined, vm.defineFailure(o.Ref(), p.keyRef)
		}
	}
	return o, nil
}

// hostGetOwnPropertyDescriptor implements Object.getOwnPropertyDescriptor(O, P): the descriptor
// of O's own property P, or undefined if absent.
func hostGetOwnPropertyDescriptor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o, err := vm.toObject(arg(args, 0)) // ToObject(O): a nullish O throws, a primitive boxes (String char descriptors)
	if err != nil {
		return value.Undefined, err
	}
	keyRef, err := vm.propKeyOfInline(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(o.Ref()); ok {
		return vm.proxyGetOwnProperty(t, h, keyRef)
	}
	return vm.targetOwnDescriptor(o.Ref(), keyRef)
}

// makeAccessorDescriptor builds a fresh { get, set, enumerable, configurable } object — the
// getOwnPropertyDescriptor result for an accessor property.
func (vm *VM) makeAccessorDescriptor(getter, setter value.Value, flags uint32) (value.Value, error) {
	return vm.newResult(value.ResultAccessorDesc, getter, setter, value.Bool(flags&value.PropEnumerable != 0), value.Bool(flags&value.PropConfigurable != 0))
}

// hostGetOwnPropertyNames implements Object.getOwnPropertyNames(O): all own string-keyed
// property names — unlike Object.keys, INCLUDING non-enumerable ones (array indices and length
// first, then named entries).
func hostGetOwnPropertyNames(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o, err := vm.toObject(arg(args, 0)) // ToObject: throws on null/undefined, boxes a primitive
	if err != nil {
		return value.Undefined, err
	}
	if !o.IsObjectLike() {
		return vm.newArray(0)
	}
	ref := o.Ref()
	vm.maybeMaterializeFuncTail(ref) // getOwnPropertyNames reports the non-enumerable lazy tail
	if t, h, ok := vm.proxyParts(ref); ok {
		return vm.proxyOwnKeysFiltered(t, h, false) // string keys
	}
	// [[OwnPropertyKeys]] on a deferred namespace evaluates the module even when the caller keeps only
	// the string keys.
	if derr := vm.deferredTouch(ref, 0); derr != nil {
		return value.Undefined, derr
	}
	base := len(vm.refStack)
	defer func() { vm.refStack = vm.refStack[:base] }()
	if vm.refStack, err = vm.appendOwnStringKeys(vm.refStack, ref, false); err != nil {
		return value.Undefined, err
	}
	return vm.keyRefArray(vm.refStack[base:])
}

// protoNotObject is V8's kProtoObjectOrNull for a prototype v that is neither an object nor null.
func (vm *VM) protoNotObject(v value.Value) error {
	return vm.throwType("Object prototype may only be an Object or null: " + vm.NoSideEffectsToString(v))
}

// hostObjectCreate implements Object.create(proto[, props]): a fresh object whose [[Prototype]]
// is proto (an object or null), with optional own properties from a Properties object.
func hostObjectCreate(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	proto := arg(args, 0)
	if !proto.IsObjectLike() && proto != value.Null {
		return value.Undefined, vm.protoNotObject(proto)
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	protoRef := uint32(0)
	if proto.IsObjectLike() {
		protoRef = proto.Ref()
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, protoRef) // null proto => 0
	if vm.shapes {
		vm.stampRoot(obj.Ref())
	}
	if props := arg(args, 1); props != value.Undefined {
		if _, err := hostObjectDefineProperties(vm, value.Undefined, []value.Value{obj, props}); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}

// hostSetPrototypeOf implements Object.setPrototypeOf(O, proto): retarget O's [[Prototype]].
func hostSetPrototypeOf(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if o == value.Undefined || o == value.Null {
		return value.Undefined, vm.throwType("Object.setPrototypeOf called on null or undefined")
	}
	if !o.IsObjectLike() {
		return o, nil // a non-nullish primitive is returned unchanged
	}
	proto := arg(args, 1)
	if proto != value.Null && !proto.IsObjectLike() {
		return value.Undefined, vm.protoNotObject(proto)
	}
	// [[SetPrototypeOf]] (proxy-aware via setProtoResult → ordinarySetProto, which enforces the
	// immutable %Object.prototype%, non-extensible, and cycle rejections). Object.setPrototypeOf throws
	// on a false result (Reflect.setPrototypeOf returns it as false instead).
	ok, err := vm.setProtoResult(o.Ref(), proto)
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return value.Undefined, vm.setPrototypeFailure(o.Ref(), false)
	}
	return o, nil
}

// hostPropertyIsEnumerable implements Object.prototype.propertyIsEnumerable(P): true iff P is an
// own property of `this` with the enumerable attribute set.
func hostPropertyIsEnumerable(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	kr, name, err := vm.propKeyArg(arg(args, 0)) // 1. ToPropertyKey(V) — before ToObject(this)
	if err != nil {
		return value.Undefined, err
	}
	o, err := vm.toObject(this) // 2. ToObject(this) — throws TypeError for null/undefined, boxes a primitive
	if err != nil {
		return value.Undefined, err
	}
	ref := o.Ref()
	if t, h, ok := vm.proxyParts(ref); ok {
		desc, derr := vm.proxyGetOwnProperty(t, h, kr)
		if derr != nil {
			return value.Undefined, derr
		}
		if desc == value.Undefined {
			return value.False, nil
		}
		_, ev := vm.descGet(desc, "enumerable")
		return value.Bool(vm.toBoolean(ev)), nil
	}
	if elems := vm.arrayElements(ref); elems != 0 && name != "" {
		if idx, ok := canonicalIndexString(name); ok {
			// Bound by both length and cap, and answer here only when the slot is a real dense element:
			// `length > cap` is legal (growElemLength extends length without growing storage), and a sparse
			// index's value lives in the named-entry lookup below (`a[134217728]=1;
			// a.propertyIsEnumerable("134217728")` must be true). A hole inside [0, cap) is not an own property
			// either, so it falls through to getOwnProp.
			cap := vm.readU32(elems, value.ElemCapOff)
			if l := vm.readU32(elems, value.ElemLengthOff); l < cap {
				cap = l
			}
			if idx < cap && !vm.rawSlot(elems, idx).IsMissing() {
				return value.Bool(vm.elemFlags(elems, idx)&value.PropEnumerable != 0), nil
			}
			// not a present dense element — fall through to the named-entry path
		}
	} else if dict := vm.arrayDict(ref); dict != 0 && name != "" {
		if idx, ok := canonicalIndexString(name); ok {
			if _, flags, found := vm.dictGet(dict, idx); found {
				return value.Bool(flags&value.PropEnumerable != 0), nil
			}
			// absent in the dict — may be an accessor evicted to a named entry (getOwnProp below)
		}
	}
	if ta := vm.typedArrayParts(ref); ta != 0 && name != "" {
		// A typed array's numeric keys are its elements: an index in range is enumerable, and any other
		// numeric key ("2" past the end, "-0", "1.5") names no property at all.
		if idx, ok := canonicalIndexString(name); ok {
			return value.Bool(!vm.taDetached(ta) && idx < vm.taLength(ta)), nil
		}
		if _, ok := canonicalNumericIndex(name); ok {
			return value.False, nil
		}
	}
	if err := vm.nsOwnPropertyGuard(ref, kr); err != nil { // reports via [[GetOwnProperty]] → [[Get]]
		return value.Undefined, err
	}
	if _, flags, found := vm.getOwnProp(ref, kr); found {
		return value.Bool(flags&value.PropEnumerable != 0), nil
	}
	// A String exotic object's indexed own properties live in [[StringData]], not the entry chain:
	// [[GetOwnProperty]] step 3 falls through to StringGetOwnProperty, which reports an in-range index
	// as writable:false, enumerable:true, configurable:false. "length" is answered above.
	if n, isStr := vm.boxedStringUnitLen(ref); isStr && name != "" {
		if idx, ok := canonicalIndexString(name); ok && int(idx) < n {
			return value.True, nil
		}
	}
	return value.False, nil
}

// hostObjectPreventExtensions implements Object.preventExtensions(O): mark O non-extensible (no new
// own property may be added), returning O. A non-object is returned unchanged (ES2015).
func hostObjectPreventExtensions(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return o, nil
	}
	ok, err := vm.doPreventExtensions(o)
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return value.Undefined, vm.preventExtensionsFailure(o, "preventExtensions")
	}
	return o, nil
}

// doPreventExtensions performs O.[[PreventExtensions]] (proxy-aware, so a proxy's trap runs) and reports
// its boolean result. SetIntegrityLevel / Object.preventExtensions throw a TypeError when it is false.
func (vm *VM) doPreventExtensions(o value.Value) (bool, error) {
	if t, h, ok := vm.proxyParts(o.Ref()); ok {
		return vm.proxyPreventExtensions(t, h)
	}
	// A TypedArray's [[PreventExtensions]] returns false unless IsTypedArrayFixedLength: its indices
	// are non-configurable own properties whose existence can change under a resize. So
	// freeze/seal/preventExtensions over a resizable (non-shared) buffer is a TypeError.
	if ta := vm.typedArrayParts(o.Ref()); ta != 0 && !vm.isTypedArrayFixedLength(ta) {
		return false, nil
	}
	vm.preventExtensions(o.Ref())
	return true, nil
}

// isTypedArrayFixedLength is the spec predicate of the same name: an auto-length (length-tracking)
// view is never fixed, and neither is a view over a resizable ArrayBuffer. A growable SharedArrayBuffer
// is excluded — it only ever grows, so no index an observer already saw can disappear.
func (vm *VM) isTypedArrayFixedLength(taCell uint32) bool {
	if vm.readU32(taCell, value.TAFlagsOff)&value.TALengthTracking != 0 {
		return false
	}
	ab, _ := vm.taBufferCell(taCell)
	if ab == 0 {
		return true
	}
	flags := vm.readU32(ab, value.ABFlagsOff)
	return flags&value.ABResizable == 0 || flags&value.ABShared != 0
}

// hostObjectIsExtensible implements Object.isExtensible(O): whether new own properties may be added.
// A non-object is never extensible (ES2015 returns false rather than throwing).
func hostObjectIsExtensible(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return value.False, nil
	}
	if t, h, ok := vm.proxyParts(o.Ref()); ok {
		b, err := vm.proxyIsExtensible(t, h)
		return value.Bool(b), err
	}
	return value.Bool(vm.isExtensible(o.Ref())), nil
}

// taIntegrityIndexCount is how many Integer-Indexed exotic own keys SetIntegrityLevel /
// TestIntegrityLevel visit on objRef; 0 when it is not a typed array.
//
// Both walk [[OwnPropertyKeys]], and a typed array's first keys are its element indices
// (10.4.5.6 step 1). Each is {writable, enumerable, configurable: true} (10.4.5.1), and the exotic
// [[DefineOwnProperty]] rejects [[Configurable]]: false (10.4.5.3 step 1.b.ii). So:
//
//   - SetIntegrityLevel at either level (7.3.15) throws on the first index, so a non-empty view can
//     be neither sealed nor frozen; a zero-length one succeeds vacuously.
//   - TestIntegrityLevel (7.3.16 step 5.b.i) sees a configurable key and answers false.
//
// V8/node deviates for the sealed level only (Object.seal(new Int8Array(1)) succeeds); JSC matches
// the spec, and test262's staging/built-ins/Object/seal/seal-variable-length-typed-arrays.js asserts
// the throw, so the spec reading is implemented.
func (vm *VM) taIntegrityIndexCount(objRef uint32) uint32 {
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		return vm.taLength(ta)
	}
	return 0
}

// integrityDesc builds the partial descriptor SetIntegrityLevel applies to each key: {configurable:
// false} for seal (and for a frozen accessor), {configurable:false, writable:false} for a frozen data
// property. Passed to the proxy's [[DefineOwnProperty]] trap, so it must be a real descriptor object.
func (vm *VM) integrityDesc(lockWritable bool) (value.Value, error) {
	d, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.SetProperty(d, "configurable", value.False); err != nil {
		return value.Undefined, err
	}
	if lockWritable {
		if err := vm.SetProperty(d, "writable", value.False); err != nil {
			return value.Undefined, err
		}
	}
	return d, nil
}

// setIntegrityProxy runs the generic SetIntegrityLevel(O, level) for a proxy O (PreventExtensions —
// step 1 — is the caller's job). The ordinary fast path in seal/freeze rewrites own-entry flag bits
// directly and so never fires a proxy's traps; a proxy must instead visit each [[OwnPropertyKeys]]
// result through [[GetOwnProperty]] (frozen, to classify data vs accessor) and [[DefineOwnProperty]].
func (vm *VM) setIntegrityProxy(objRef uint32, frozen bool) error {
	keys, err := vm.allOwnKeys(objRef) // [[OwnPropertyKeys]] (proxy-aware)
	if err != nil {
		return err
	}
	for _, k := range keys {
		keyRef, err := vm.propKeyOf(k) // canonicalize: a string key must be the interned ref the target stores
		if err != nil {
			return err
		}
		lockWritable := false
		if frozen {
			cur, err := vm.ownDescriptorResult(objRef, keyRef) // [[GetOwnProperty]]
			if err != nil {
				return err
			}
			if cur == value.Undefined {
				continue
			}
			hasGet, _ := vm.descGet(cur, "get")
			hasSet, _ := vm.descGet(cur, "set")
			lockWritable = !(hasGet || hasSet) // a data descriptor also locks [[Writable]]
		}
		desc, err := vm.integrityDesc(lockWritable)
		if err != nil {
			return err
		}
		// Read now: a trap may have revoked it.
		t, h, _ := vm.proxyParts(objRef)
		ok, err := vm.proxyDefineOwnProperty(t, h, keyRef, desc) // DefinePropertyOrThrow
		if err != nil {
			return err
		}
		if !ok {
			return vm.throwType("Cannot lock property '" + vm.keyName(keyRef) + "' to the requested integrity level")
		}
	}
	return nil
}

// testIntegrityProxy runs the generic TestIntegrityLevel(O, level) for a proxy O — like setIntegrityProxy,
// the ordinary fast path reads own-entry flags directly and would miss the proxy's traps.
func (vm *VM) testIntegrityProxy(objRef uint32, frozen bool) (bool, error) {
	ext, err := vm.isExtensibleResult(objRef)
	if err != nil {
		return false, err
	}
	if ext {
		return false, nil
	}
	keys, err := vm.allOwnKeys(objRef)
	if err != nil {
		return false, err
	}
	for _, k := range keys {
		keyRef, err := vm.propKeyOf(k) // canonicalize string keys (see setIntegrityProxy)
		if err != nil {
			return false, err
		}
		cur, err := vm.ownDescriptorResult(objRef, keyRef)
		if err != nil {
			return false, err
		}
		if cur == value.Undefined {
			continue
		}
		if _, cv := vm.descGet(cur, "configurable"); vm.toBoolean(cv) {
			return false, nil
		}
		if frozen {
			hasGet, _ := vm.descGet(cur, "get")
			hasSet, _ := vm.descGet(cur, "set")
			if !(hasGet || hasSet) { // a data property must also be non-writable
				if _, wv := vm.descGet(cur, "writable"); vm.toBoolean(wv) {
					return false, nil
				}
			}
		}
	}
	return true, nil
}

// preventExtensionsFailure is V8's TypeError for an Object.preventExtensions / seal / freeze whose
// [[PreventExtensions]] returned false.
func (vm *VM) preventExtensionsFailure(o value.Value, op string) error {
	if _, h, ok := vm.proxyParts(o.Ref()); ok {
		if vm.interceptorOf(h) == nil {
			return vm.throwType("'preventExtensions' on proxy: trap returned falsish")
		}
		switch op {
		case "freeze":
			return vm.throwType("Cannot freeze")
		case "seal":
			return vm.throwType("Cannot seal")
		}
		return vm.throwType("Cannot prevent extensions")
	}
	switch op {
	case "freeze":
		return vm.throwType("Object.freeze failed: [[PreventExtensions]] returned false")
	case "seal":
		return vm.throwType("Object.seal failed: [[PreventExtensions]] returned false")
	}
	return vm.throwType("Object.preventExtensions called on object whose [[PreventExtensions]] returned false")
}

// hostObjectSeal implements Object.seal(O): preventExtensions plus mark every own property
// non-configurable, returning O. A non-object is returned unchanged. Array elements have no
// per-element flags, so a sealed array's indices stay configurable.
func hostObjectSeal(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return o, nil
	}
	if ok, err := vm.doPreventExtensions(o); err != nil { // SetIntegrityLevel step 1 — throws if false
		return value.Undefined, err
	} else if !ok {
		return value.Undefined, vm.preventExtensionsFailure(o, "seal")
	}
	if _, _, isProxy := vm.proxyParts(o.Ref()); isProxy { // a proxy locks via its traps, not own-entry flags
		if err := vm.setIntegrityProxy(o.Ref(), false); err != nil {
			return value.Undefined, err
		}
		return o, nil
	}
	// Index "0" of a typed array is the first key SetIntegrityLevel visits and it rejects the redefine
	// (see taIntegrityIndexCount). The throw precedes the raw flag writes below so a rejected seal
	// leaves every other own property configurable.
	if vm.taIntegrityIndexCount(o.Ref()) > 0 {
		return value.Undefined, vm.throwType("Cannot redefine property '0' of a typed array")
	}
	vm.shapeDemote(o.Ref())
	vm.forEachEntry(o.Ref(), func(cellRef uint32, eOff int, _ uint32) bool {
		f := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if !isOwnProperty(f) { // a private element has no property key: [[OwnPropertyKeys]] never yields it
			return true
		}
		vm.writeU32(cellRef, eOff+value.PropFlagsOff, f&^value.PropConfigurable)
		return true
	})
	if elems := vm.arrayElements(o.Ref()); elems != 0 { // seal the dense elements (non-configurable)
		if err := vm.arraySetIntegrity(elems, false); err != nil {
			return value.Undefined, err
		}
	} else if dict := vm.arrayDict(o.Ref()); dict != 0 {
		vm.dictSetIntegrity(dict, false)
	}
	return o, nil
}

// SetIntegrityLevel is SetIntegrityLevel(o, frozen), or (o, sealed) when frozen is false: V8's
// Object::SetIntegrityLevel. A non-object is left as it is.
func (vm *VM) SetIntegrityLevel(o value.Value, frozen bool) error {
	level := hostObjectSeal
	if frozen {
		level = hostObjectFreeze
	}
	_, err := level(vm, value.Undefined, []value.Value{o})
	return err
}

// hostObjectFreeze implements Object.freeze(O): preventExtensions plus mark every own property
// non-configurable and every own data property non-writable, returning O. A non-object is returned
// unchanged. Accessors only lose their configurable bit; as with seal, dense elements stay writable.
func hostObjectFreeze(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return o, nil
	}
	if ok, err := vm.doPreventExtensions(o); err != nil { // SetIntegrityLevel step 1 — throws if false
		return value.Undefined, err
	} else if !ok {
		return value.Undefined, vm.preventExtensionsFailure(o, "freeze")
	}
	if _, _, isProxy := vm.proxyParts(o.Ref()); isProxy { // a proxy locks via its traps, not own-entry flags
		if err := vm.setIntegrityProxy(o.Ref(), true); err != nil {
			return value.Undefined, err
		}
		return o, nil
	}
	// A non-empty typed array cannot be frozen either (see taIntegrityIndexCount); the throw precedes the
	// raw flag writes.
	if vm.taIntegrityIndexCount(o.Ref()) > 0 {
		return value.Undefined, vm.throwType("Cannot redefine property '0' of a typed array")
	}
	// A Module Namespace cannot be frozen: SetIntegrityLevel(frozen) defines {[[Configurable]]: false,
	// [[Writable]]: false} on every own key and the namespace exotic [[DefineOwnProperty]] rejects
	// [[Writable]]: false, so the first string export throws. Symbol keys and Object.seal are accepted.
	// The throw precedes the raw flag writes.
	if vm.isNamespace(o.Ref()) {
		var frozenKey uint32
		vm.forEachEntry(o.Ref(), func(cellRef uint32, eOff int, nameRef uint32) bool {
			if !vm.isSymbolKey(nameRef) {
				frozenKey = nameRef
				return false
			}
			return true
		})
		if frozenKey != 0 {
			return value.Undefined, vm.throwType("Cannot redefine property '" + vm.keyName(frozenKey) + "' of a module namespace object")
		}
	}
	// A mapped arguments object: clearing [[Writable]] on a mapped index severs its alias with the
	// parameter binding (as vm.defineOwnProperty does; see reflect.go argDetachBox/argUnmap). Freeze
	// writes the flags raw below, bypassing that path, so it severs itself. Object.seal must not sever:
	// it leaves [[Writable]] set.
	mappedArgs := vm.isArgumentsObject(o.Ref())
	vm.notePromiseObject(o.Ref())
	vm.shapeDemote(o.Ref())
	vm.forEachEntry(o.Ref(), func(cellRef uint32, eOff int, nameRef uint32) bool {
		f := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if !isOwnProperty(f) {
			return true // a private element is not an own key — freezing must leave `o.#x = v` working
		}
		f &^= value.PropConfigurable
		if f&value.PropAccessor == 0 {
			f &^= value.PropWritable
			if mappedArgs && vm.argMappedBox(o.Ref(), nameRef) != 0 {
				// Unshare (argDetachBox's body, inlined to avoid a nested forEachEntry): replace the
				// KindBox alias with the current value stored inline, then drop the ParameterMap
				// entry. argMappedBox already established nameRef is an in-range index string.
				vm.writeCellValue(cellRef, eOff+value.PropValueOff, vm.entryValue(cellRef, eOff))
				if idx, ok := vm.canonicalIndexKeyRef(nameRef); ok {
					vm.argUnmap(o.Ref(), idx)
				}
			}
		}
		vm.writeU32(cellRef, eOff+value.PropFlagsOff, f)
		return true
	})
	if err := vm.freezeDataAccessors(o.Ref()); err != nil {
		return value.Undefined, err
	}
	if o.Ref() == vm.globalObj {
		// Freeze writes flags RAW (above), bypassing defineOwnProp's repurpose hook: every global
		// just lost its writable bit, so the cached free-global WRITE fast path must die.
		vm.bumpGlobalGen()
	}
	if elems := vm.arrayElements(o.Ref()); elems != 0 { // freeze the dense elements + lock "length"
		if err := vm.arraySetIntegrity(elems, true); err != nil {
			return value.Undefined, err
		}
	} else if dict := vm.arrayDict(o.Ref()); dict != 0 {
		vm.dictSetIntegrity(dict, true)
	}
	return o, nil
}

// hostObjectIsSealed implements Object.isSealed(O): true iff O is non-extensible and every own
// property is non-configurable. A non-object is vacuously sealed (true). (Array elements are not
// inspected — see hostObjectSeal's limitation.)
func hostObjectIsSealed(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return value.True, nil
	}
	if _, _, isProxy := vm.proxyParts(o.Ref()); isProxy { // a proxy reports integrity via its traps
		b, err := vm.testIntegrityProxy(o.Ref(), false)
		return value.Bool(b), err
	}
	if vm.isExtensible(o.Ref()) {
		return value.False, nil
	}
	if vm.isNamespace(o.Ref()) {
		b, err := vm.nsTestIntegrity(o.Ref(), false)
		return value.Bool(b), err
	}
	if elems := vm.arrayElements(o.Ref()); elems != 0 && !vm.arrayIntegrityHolds(elems, false) {
		return value.False, nil // a dense element is still configurable
	} else if dict := vm.arrayDict(o.Ref()); dict != 0 && !vm.dictIntegrityHolds(dict, false) {
		return value.False, nil
	}
	if vm.taIntegrityIndexCount(o.Ref()) > 0 {
		return value.False, nil // a typed array's element index is configurable — see taIntegrityIndexCount
	}
	sealed := true
	vm.forEachEntry(o.Ref(), func(cellRef uint32, eOff int, _ uint32) bool {
		f := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if isOwnProperty(f) && f&value.PropConfigurable != 0 { // private elements carry no property key
			sealed = false
			return false
		}
		return true
	})
	return value.Bool(sealed), nil
}

// hostObjectIsFrozen implements Object.isFrozen(O): true iff O is non-extensible and every own
// property is non-configurable and every own DATA property is non-writable. A non-object is
// vacuously frozen (true). (Array elements are not inspected — see hostObjectFreeze's limitation.)
func hostObjectIsFrozen(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	o := arg(args, 0)
	if !o.IsObjectLike() {
		return value.True, nil
	}
	if _, _, isProxy := vm.proxyParts(o.Ref()); isProxy { // a proxy reports integrity via its traps
		b, err := vm.testIntegrityProxy(o.Ref(), true)
		return value.Bool(b), err
	}
	if vm.isExtensible(o.Ref()) {
		return value.False, nil
	}
	if vm.isNamespace(o.Ref()) {
		b, err := vm.nsTestIntegrity(o.Ref(), true)
		return value.Bool(b), err
	}
	if elems := vm.arrayElements(o.Ref()); elems != 0 && !vm.arrayIntegrityHolds(elems, true) {
		return value.False, nil // a dense element is still writable/configurable, or length is writable
	} else if dict := vm.arrayDict(o.Ref()); dict != 0 && !vm.dictIntegrityHolds(dict, true) {
		return value.False, nil
	}
	if vm.taIntegrityIndexCount(o.Ref()) > 0 {
		return value.False, nil // a typed array's element index is configurable — see taIntegrityIndexCount
	}
	frozen := true
	vm.forEachEntry(o.Ref(), func(cellRef uint32, eOff int, _ uint32) bool {
		f := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if !isOwnProperty(f) { // a `#x` stamped onto an already-frozen object does not unfreeze it
			return true
		}
		if f&value.PropConfigurable != 0 || (f&value.PropAccessor == 0 && f&value.PropWritable != 0) {
			frozen = false
			return false
		}
		return true
	})
	return value.Bool(frozen), nil
}
