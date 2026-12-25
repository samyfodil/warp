package runtime

// Annex B 2.2.2: the legacy Object.prototype accessor helpers __defineGetter__ / __defineSetter__ /
// __lookupGetter__ / __lookupSetter__.

import "github.com/samyfodil/warp/internal/value"

func hostDefineGetter(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.annexbDefineAccessor(this, arg(args, 0), arg(args, 1), true)
}

func hostDefineSetter(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.annexbDefineAccessor(this, arg(args, 0), arg(args, 1), false)
}

func hostLookupGetter(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.annexbLookupAccessor(this, arg(args, 0), true)
}

func hostLookupSetter(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	return vm.annexbLookupAccessor(this, arg(args, 0), false)
}

// annexbDefineAccessor is __defineGetter__ (isGetter) / __defineSetter__. The callable check happens before
// ToPropertyKey, so a non-callable fn short-circuits without coercing the key.
func (vm *VM) annexbDefineAccessor(this, p, fn value.Value, isGetter bool) (value.Value, error) {
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	label := "__defineSetter__"
	if isGetter {
		label = "__defineGetter__"
	}
	if !fn.IsFunction() {
		return value.Undefined, vm.throwType("Object.prototype." + label + ": Expecting function")
	}
	keyRef, name, err := vm.propKeyArg(p)
	if err != nil {
		return value.Undefined, err
	}
	// The descriptor is a spec record with exactly these fields: going through a heap object and
	// ToPropertyDescriptor would let an inherited Object.prototype.set/get leak into the other half.
	rec := descFields{hasEnum: true, enumerable: true, hasConfig: true, configurable: true}
	if isGetter {
		rec.hasGet, rec.getter = true, fn
	} else {
		rec.hasSet, rec.setter = true, fn
	}
	ok, err := vm.defineFromFields(o.Ref(), keyRef, name, rec)
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return value.Undefined, vm.throwType("Object.prototype." + label + ": cannot redefine property")
	}
	return value.Undefined, nil
}

// annexbLookupAccessor is __lookupGetter__ / __lookupSetter__: walk the prototype chain returning the first own
// accessor's get/set; the first own data property (including array index/length, string chars) stops the walk.
func (vm *VM) annexbLookupAccessor(this, p value.Value, isGetter bool) (value.Value, error) {
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	keyRef, name, err := vm.propKeyArg(p)
	if err != nil {
		return value.Undefined, err
	}
	if vm.isPrivateSymRef(keyRef) { // o's own element only, as V8 looks a private name up
		cell, off, flags, found := vm.privateSymEntry(o.Ref(), keyRef)
		if !found || flags&value.PropAccessor == 0 {
			return value.Undefined, nil
		}
		acc := vm.entryPayload(cell, off)
		if isGetter {
			return vm.accessorGetter(acc), nil
		}
		return vm.accessorSetter(acc), nil
	}
	isSym := vm.isSymbolKey(keyRef)
	for cur := o; cur.IsObjectLike(); {
		ref := cur.Ref()
		if t, h, ok := vm.proxyParts(ref); ok {
			descV, derr := vm.proxyGetOwnProperty(t, h, keyRef)
			if derr != nil {
				return value.Undefined, derr
			}
			if descV != value.Undefined {
				return vm.descAccessorHalf(descV, isGetter), nil
			}
			proto, perr := vm.getProtoResult(ref) // through ref: the trap may have revoked it
			if perr != nil {
				return value.Undefined, perr
			}
			cur = proto
			continue
		}
		eCell, eOff, flags, found := vm.ownEntry(ref, keyRef)
		switch {
		case found && vm.legacyEntry(eCell, eOff, flags):
			// V8 passes over a sloppy function's caller or arguments, an AccessorInfo, to the next level.
		case found:
			if flags&value.PropAccessor == 0 {
				return value.Undefined, nil
			}
			acc := vm.entryPayload(eCell, eOff)
			if vm.isLazyDataGetter(vm.accessorGetter(acc)) { // a lazy data property is a data property
				return value.Undefined, nil
			}
			if isGetter {
				return vm.accessorGetter(acc), nil
			}
			return vm.accessorSetter(acc), nil
		case !isSym && vm.hasOwnProp(ref, name):
			return value.Undefined, nil
		}
		if np := vm.readU32(ref, value.ObjProtoOff); np != 0 {
			cur = vm.refValue(np)
		} else {
			cur = value.Null
		}
	}
	return value.Undefined, nil
}

// hostProtoGet / hostProtoSet back the Object.prototype.__proto__ accessor (Annex B 2.2.1).
func hostProtoGet(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	o, err := vm.toObject(this)
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(o.Ref()); ok {
		return vm.proxyGetProto(t, h)
	}
	if p := vm.readU32(o.Ref(), value.ObjProtoOff); p != 0 {
		return vm.refValue(p), nil
	}
	return value.Null, nil
}

func hostProtoSet(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if this == value.Undefined || this == value.Null {
		return value.Undefined, vm.throwType("set Object.prototype.__proto__ called on null or undefined")
	}
	proto := arg(args, 0)
	if proto != value.Null && !proto.IsObjectLike() {
		return value.Undefined, nil
	}
	if !this.IsObjectLike() {
		return value.Undefined, nil
	}
	ok, err := vm.setProtoResult(this.Ref(), proto)
	if err != nil {
		return value.Undefined, err
	}
	if !ok {
		return value.Undefined, vm.setPrototypeFailure(this.Ref(), true)
	}
	return value.Undefined, nil
}

// installProtoAccessor defines the __proto__ accessor on %Object.prototype% (enumerable:false, configurable:true).
func (vm *VM) installProtoAccessor(objProto value.Value) error {
	getter, err := vm.DefineHostFunc(objectPrototypeGetProtoFn)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(getter.Ref(), "get __proto__"); err != nil {
		return err
	}
	if err := vm.setFuncLength(getter.Ref(), 0); err != nil {
		return err
	}
	setter, err := vm.DefineHostFunc(hostProtoSet)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(setter.Ref(), "set __proto__"); err != nil {
		return err
	}
	if err := vm.setFuncLength(setter.Ref(), 1); err != nil {
		return err
	}
	key, err := vm.internPropKey("__proto__")
	if err != nil {
		return err
	}
	return vm.defineAccessor(objProto.Ref(), key, getter, setter, value.PropConfigurable)
}

// descAccessorHalf returns the [[Get]] or [[Set]] of a descriptor object, or undefined for a data descriptor.
func (vm *VM) descAccessorHalf(descV value.Value, isGetter bool) value.Value {
	if !descV.IsObjectLike() {
		return value.Undefined
	}
	if !vm.hasOwnProp(descV.Ref(), "get") && !vm.hasOwnProp(descV.Ref(), "set") {
		return value.Undefined
	}
	field := "set"
	if isGetter {
		field = "get"
	}
	v, _ := vm.getMember(descV.Ref(), field)
	return v
}
