package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Prototypes. The object cell's ObjProtoOff (off 8) holds the [[Prototype]] link; getProp walks it.
// `new F()` links a fresh instance to F.prototype (opSetProto).

// opSetProto links obj's [[Prototype]] to ctor.prototype — the `class C extends ctor` prototype step
// (protoParent = Get(superclass, "prototype")). A non-object ctor.prototype leaves the instance's
// prototype null (the ordinary-object default); a throwing `prototype` getter propagates (spec).
func (vm *VM) opSetProto(obj, ctor value.Value) error {
	vm.bumpForOfEpoch()
	if !obj.IsObjectLike() {
		return nil
	}
	vm.noteProtoChange(obj.Ref())
	if ctor == value.Null { // `class C extends null`: protoParent is null → C.prototype.[[Prototype]] = null
		vm.writeU32(obj.Ref(), value.ObjProtoOff, 0)
		vm.shapeDemote(obj.Ref())
		return nil
	}
	if !ctor.IsObjectLike() {
		return nil
	}
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return err
	}
	proto, gerr := vm.getMemberValue(ctor, protoKey) // spec Get: invokes a getter / proxy trap, propagates throws
	if gerr != nil {
		return gerr
	}
	// ClassDefinitionEvaluation: protoParent must be an Object or null, else a TypeError (e.g. a bound
	// function has no "prototype" → undefined, or a prototype getter returns a primitive).
	if proto == value.Null {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, 0)
		vm.shapeDemote(obj.Ref())
		return nil
	}
	if !proto.IsObjectLike() {
		return vm.throwType("Class extends value does not have valid prototype property " + vm.NoSideEffectsToString(proto))
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, proto.Ref())
	vm.shapeDemote(obj.Ref())
	return nil
}

// checkSuperCtor is OpCheckSuperCtor (and SvcCheckSuperCtor): `class C extends sc` requires the
// heritage to be null or a constructor, checked BEFORE reading sc.prototype, so extending a
// non-constructor never observes a .prototype get.
func (vm *VM) checkSuperCtor(sc value.Value) error {
	if sc.Kind != value.KindNull && !vm.isConstructor(sc) {
		return vm.throwType("Class extends value " + vm.NoSideEffectsToString(sc) + " is not a constructor or null")
	}
	return nil
}

// opSetProtoObj is OpSetProtoObj (and SvcSetProtoObj): obj.[[Prototype]] = src for class static
// inheritance (src is the constructor object) and the object-literal `__proto__: value` setter. An
// object-like src sets the prototype, null sets it to null — or to %FunctionPrototype% when
// heritage is set (`class C extends null`: the constructor parent) — and any other value is
// ignored (no own property is created).
func (vm *VM) opSetProtoObj(obj, src value.Value, heritage bool) {
	vm.bumpForOfEpoch()
	if !obj.IsObjectLike() {
		return
	}
	vm.noteProtoChange(obj.Ref())
	if src.IsObjectLike() {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, src.Ref())
		vm.shapeDemote(obj.Ref())
	} else if src == value.Null {
		proto := uint32(0)
		if heritage {
			proto = vm.funcProto
		}
		vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
		vm.shapeDemote(obj.Ref())
	}
}

// clearOwnEnumIndex is OpClearEnumIndex (and SvcClearEnumIndex), a computed-key class member's
// finalize: on an object-like receiver, clear the [[Enumerable]] bit of its own property named by
// key (a ToPropertyKey'd value, converted to its property-key ref); anything else is a no-op.
func (vm *VM) clearOwnEnumIndex(obj, key value.Value) error {
	if !obj.IsObjectLike() {
		return nil
	}
	keyRef, err := vm.propKeyOf(key)
	if err != nil {
		return err
	}
	vm.clearOwnEnum(obj.Ref(), keyRef)
	return nil
}

// defineAccessorIndex is OpDefineGetterIndex / OpDefineSetterIndex (and their staged services), a
// computed-key accessor half: on an object-like receiver, install fn as the getter (or setter) of its
// own property named by key (converted to its property-key ref); anything else is a no-op.
func (vm *VM) defineAccessorIndex(obj, key, fn value.Value, getter bool) error {
	if !obj.IsObjectLike() {
		return nil
	}
	keyRef, err := vm.propKeyOf(key)
	if err != nil {
		return err
	}
	return vm.defineAccessorHalf(obj.Ref(), keyRef, fn, getter)
}

// InstanceOf exposes the `o instanceof ctor` test to host builtins — e.g. assert.throws checking
// a thrown value's type against an expected error constructor.
func (vm *VM) InstanceOf(o, ctor value.Value) (bool, error) { return vm.instanceOf(o, ctor) }

// instanceOf is the InstanceofOperator(V, target) abstract operation for `o instanceof ctor`: it
// consults a @@hasInstance method on ctor (so a custom one — or Function.prototype's default — runs),
// otherwise requires a callable ctor and falls back to OrdinaryHasInstance.
func (vm *VM) instanceOf(o, ctor value.Value) (bool, error) {
	if !ctor.IsObjectLike() {
		return false, vm.throwType("right-hand side of 'instanceof' is not an object")
	}
	if vm.symHasInstance != 0 {
		m, err := vm.getMethod(ctor, vm.symHasInstance) // GetMethod: undefined if absent/nullish, throws if non-callable
		if err != nil {
			return false, err
		}
		if m != value.Undefined {
			res, cerr := vm.call1(m, ctor, o)
			if cerr != nil {
				return false, cerr
			}
			return vm.toBoolean(res), nil
		}
	}
	if !ctor.IsFunction() {
		return false, vm.throwType("right-hand side of 'instanceof' is not callable")
	}
	return vm.ordinaryHasInstance(ctor, o)
}

// hostFunctionHasInstance is the default Function.prototype[@@hasInstance](V): OrdinaryHasInstance(this, V).
func hostFunctionHasInstance(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	res, err := vm.ordinaryHasInstance(this, arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(res), nil
}

// ordinaryHasInstance is OrdinaryHasInstance(C, O) — the default Function.prototype[@@hasInstance]:
// false when C is not callable, a bound function defers to its target, otherwise O is an instance iff
// Get(C, "prototype") appears on O's prototype chain (a non-object prototype throws).
func (vm *VM) ordinaryHasInstance(c, o value.Value) (bool, error) {
	if !c.IsFunction() {
		return false, nil
	}
	if cell := vm.objInternal(c.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagBound {
		return vm.instanceOf(o, value.NewFunction(vm.readU32(cell, value.BoundTargetOff))) // ? InstanceofOperator(O, target)
	}
	if !o.IsObjectLike() {
		return false, nil
	}
	protoKey, err := vm.internPropKey("prototype")
	if err != nil {
		return false, err
	}
	target, err := vm.getMemberValue(c, protoKey) // trap-aware (a proxy constructor's `prototype`)
	if err != nil {
		return false, err
	}
	if !target.IsObjectLike() {
		return false, vm.throwType("the right-hand side of 'instanceof' has a non-object prototype")
	}
	// A getter or a proxy trap may have made target, which then only Go holds while the walk's traps
	// run and can collect, as V8's OrdinaryHasInstance holds it in a handle.
	defer vm.releaseRoots(vm.holdRoots(target))
	// Walk o's prototype chain via [[GetPrototypeOf]] — a proxy link (here or further up) consults
	// its getPrototypeOf trap rather than the raw ObjProtoOff slot.
	for cur := o.Ref(); ; {
		var protoVal value.Value
		if t, h, ok := vm.proxyParts(cur); ok {
			pv, perr := vm.proxyGetProto(t, h)
			if perr != nil {
				return false, perr
			}
			protoVal = pv
		} else if p := vm.readU32(cur, value.ObjProtoOff); p != 0 {
			protoVal = vm.refValue(p)
		} else {
			return false, nil
		}
		if !protoVal.IsObjectLike() {
			return false, nil
		}
		if protoVal.Ref() == target.Ref() {
			return true, nil
		}
		cur = protoVal.Ref()
	}
}
