package runtime

import (
	"fmt"
	"strconv"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/value"
)

// Boxed primitives: `new Number(x)` / `new Boolean(x)` / `new String(x)` produce an exotic object (via the internalRef mechanism) whose internal cell is a TagPrimitive cell holding the one wrapped Value, the spec's [[PrimitiveValue]]. typeof is "object", but ToPrimitive unwraps it. The wrapped value is traced by the collector (markReachable).

// boxedPrimitive returns objRef's wrapped primitive value if it is a boxed primitive (its
// internal cell is tagged TagPrimitive), or ok=false otherwise.
func (vm *VM) boxedPrimitive(objRef uint32) (value.Value, bool) {
	internal := vm.objInternal(objRef)
	if internal != 0 && vm.mem.Cell(internal).Tag == value.TagPrimitive {
		return vm.readBox(internal), true // the cell holds one Value at its body start
	}
	return value.Undefined, false
}

// setBoxedPrimitive makes objRef a boxed primitive wrapping prim: a fresh TagPrimitive internal
// cell holding prim, linked through the object's internalRef.
func (vm *VM) setBoxedPrimitive(objRef uint32, prim value.Value) error {
	cell, err := vm.mem.Alloc(value.TagPrimitive, value.BoxBodySize) // box-shaped: one Value
	if err != nil {
		return err
	}
	vm.writeBox(cell, prim)
	vm.setObjInternal(objRef, cell)
	return nil
}

// toPrimitive returns the primitive value of v: a boxed primitive yields its wrapped value, and
// every other value (a real primitive, or a plain/user object) is returned unchanged. This is the
// INFALLIBLE form used by internal rendering that has no error channel and never needs user hooks
// — it does NOT invoke user valueOf/toString/@@toPrimitive. User-observable coercion goes through
// toPrimitiveErr (and the toStringErr/toNumberErr wrappers).
func (vm *VM) toPrimitive(v value.Value) value.Value {
	if v.IsObjectLike() {
		if prim, ok := vm.boxedPrimitive(v.Ref()); ok {
			return prim
		}
	}
	return v
}

const (
	hintDefault = "default"
	hintNumber  = "number"
	hintString  = "string"
)

// toPrimitiveAfter is ToPrimitive(v, hint) for an operator's right operand once the left one's gave
// held. That may be a value the conversion just made, which nothing but Go holds, and a v whose
// conversion runs JS can collect, so held is rooted (closeRoots) while it runs.
func (vm *VM) toPrimitiveAfter(held, v value.Value, hint string) (value.Value, error) {
	if !v.IsObjectLike() {
		return v, nil
	}
	mark := vm.holdRoots(held)
	var p value.Value
	var err error
	if hint == hintNumber {
		p, err = vm.toPrimitiveErr(v, hint)
	} else {
		p, err = vm.toPrimitiveInline(v, hint)
	}
	vm.releaseRoots(mark)
	return p, err
}

// toPrimitiveErr is the spec ToPrimitive(input, hint): @@toPrimitive if present, else
// OrdinaryToPrimitive (valueOf/toString in hint order). A primitive passes through. This is the
// FALLIBLE form — it may run user code (a throwing valueOf/toString propagates) and reject a
// method that returns an object. Used by every user-observable coercion site.
func (vm *VM) toPrimitiveErr(v value.Value, hint string) (value.Value, error) {
	if !v.IsObjectLike() {
		return v, nil
	}
	// @@toPrimitive(hint) takes precedence (Date / Symbol wrappers / user hooks).
	if vm.symToPrimitive != 0 {
		exotic, err := vm.readMember(v, v.Ref(), vm.symToPrimitive)
		if err != nil {
			return value.Undefined, err
		}
		if exotic != value.Undefined && exotic != value.Null { // GetMethod: present ⇒ must be callable
			if !exotic.IsFunction() {
				return value.Undefined, vm.throwType(vm.defaultCallSite(exotic) + " is not a function")
			}
			hintV, err := vm.AllocString(hint)
			if err != nil {
				return value.Undefined, err
			}
			res, err := vm.call1(exotic, v, hintV)
			if err != nil {
				return value.Undefined, err
			}
			if res.IsObjectLike() {
				return value.Undefined, vm.throwType("Cannot convert object to primitive value")
			}
			return res, nil
		}
	}
	// OrdinaryToPrimitive looks up valueOf/toString as properties so a user override on the wrapper
	// (or its proto) wins; the default Number/String/Boolean/BigInt prototype methods read the slot.
	return vm.ordinaryToPrimitive(v, hint)
}

// ordinaryToPrimitive tries valueOf then toString (toString first for the "string" hint), returning
// the first one whose result is a primitive; a TypeError if neither yields one.
func (vm *VM) ordinaryToPrimitive(v value.Value, hint string) (value.Value, error) {
	names := [2]string{"valueOf", "toString"}
	if hint == hintString {
		names = [2]string{"toString", "valueOf"}
	}
	for _, name := range names {
		m, err := vm.getMember(v.Ref(), name)
		if err != nil {
			return value.Undefined, err
		}
		if !m.IsFunction() {
			continue
		}
		res, err := vm.Call(m, v, nil)
		if err != nil {
			return value.Undefined, err
		}
		if !res.IsObjectLike() {
			return res, nil
		}
	}
	return value.Undefined, vm.throwType("Cannot convert object to primitive value")
}

// toStringErr is the fallible ToString: ToPrimitive(string) then render. Mirrors toString, but
// ToString(symbol) is a TypeError (the explicit String(sym) / Symbol.prototype.toString render it
// via the infallible path instead).
func (vm *VM) toStringErr(v value.Value) (string, error) {
	p, err := vm.toPrimitiveErr(v, hintString)
	if err != nil {
		return "", err
	}
	if p.IsSymbol() {
		return "", vm.throwType("Cannot convert a Symbol value to a string")
	}
	if p.IsBigInt() {
		return vm.bigText(vm.bigIntOf(p), 10)
	}
	return vm.toString(p), nil
}

// toStringValue is ToString returning a string Value (not a Go string): a string passes through,
// any other value is rendered via the fallible ToString (string hint). Used by OpToString for
// template-literal substitutions, where the result feeds straight into the concatenation.
func (vm *VM) toStringValue(v value.Value) (value.Value, error) {
	if v.IsString() || v.IsStringConst() {
		return v, nil
	}
	p, err := vm.toPrimitiveErr(v, hintString)
	if err != nil {
		return value.Undefined, err
	}
	if p.IsSymbol() {
		return value.Undefined, vm.throwType("Cannot convert a Symbol value to a string")
	}
	if p.IsString() || p.IsStringConst() {
		return p, nil
	}
	if p.IsNumber() {
		if ref, ok := vm.smallIntStrRef(p.Number()); ok {
			return value.NewString(ref), nil
		}
		ref, err := arenastr.FromNumber(vm.mem, p.Number())
		return value.NewString(ref), err
	}
	if p.IsBigInt() {
		text, err := vm.bigText(vm.bigIntOf(p), 10)
		if err != nil {
			return value.Undefined, err
		}
		return vm.AllocString(text)
	}
	return vm.AllocString(vm.toString(p))
}

// toStringLength computes ToString(v).length (UTF-16 units, as an f64) without keeping the string, with the same observable side effects as toStringValueInline. Backs OpToStringLength and SvcToStringLength.
func (vm *VM) toStringLength(v value.Value) (float64, error) {
	sv, err := vm.toStringValueInline(v)
	if err != nil {
		return 0, err
	}
	ref := sv.Ref()
	if sv.IsStringConst() { // defensive: consts are materialized to String at load, so this is unusual
		s, aerr := vm.AllocString(vm.art.Strings[sv.StringConstIndex()])
		if aerr != nil {
			return 0, aerr
		}
		ref = s.Ref()
	}
	return float64(vm.strUnitLen(ref)), nil
}

// addStrLength computes length-of(l + r) without keeping the concatenation: it runs the full JS `+` (jsAdd, observably, in source order); a String result gives its UTF-16 length, a Number/BigInt add gives undefined (`.length` of a Number). Backs OpAddStrLength and SvcAddLength.
func (vm *VM) addStrLength(l, r value.Value) (value.Value, error) {
	v, err := vm.jsAdd(l, r)
	if err != nil {
		return value.Undefined, err
	}
	if v.IsString() || v.IsStringConst() {
		n, lerr := vm.toStringLength(v)
		if lerr != nil {
			return value.Undefined, lerr
		}
		return value.Number(n), nil
	}
	return value.Undefined, nil // Number / BigInt add → `.length` is undefined
}

// strCallLength computes `String(x).length` for the OpStrCallLen fold. The global "String" (const-pool index nameConst, operand C) is resolved on every call so a reassignment or deletion is observed. While it is the intrinsic %String% and x is not a Symbol, the result is ToString(x).length with no call or allocation (toStringLength). Otherwise it runs the real `String(x)` call (the intrinsic String(Symbol) returns the description where ToString(Symbol) throws) and reads `.length` as an ordinary property get. Backs OpStrCallLen and SvcStrCallLen.
func (vm *VM) strCallLength(x value.Value, nameConst uint16) (value.Value, error) {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return value.Undefined, fmt.Errorf("%w: String name const index %d", ErrUnknownOpcode, nameConst)
	}
	strFn, err := vm.readGlobalConst(keyRef, uint32(nameConst)) // throws ReferenceError if String is unbound — as `String(x)` would
	if err != nil {
		return value.Undefined, err
	}
	if vm.stringCtorRef != 0 && strFn.IsFunction() && strFn.Ref() == vm.stringCtorRef && !x.IsSymbol() {
		n, lerr := vm.toStringLength(x)
		if lerr != nil {
			return value.Undefined, lerr
		}
		return value.Number(n), nil
	}
	res, cerr := vm.call1(strFn, value.Undefined, x)
	if cerr != nil {
		return value.Undefined, cerr
	}
	lenKey, kerr := vm.internPropKey("length")
	if kerr != nil {
		return value.Undefined, kerr
	}
	lenv, gerr := vm.getMemberValue(res, lenKey)
	if gerr != nil {
		return value.Undefined, gerr
	}
	return lenv, nil
}

// strCall computes `String(x)` as a value for the OpStrCall fold, resolving the global "String" (const-pool index nameConst) on every call. While it is the intrinsic %String% and x is not a Symbol, it equals ToString(x) (toStringValue), skipping the constructor call frame; otherwise it runs the real call. Backs OpStrCall and SvcStrCall.
func (vm *VM) strCall(x value.Value, nameConst uint16) (value.Value, error) {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return value.Undefined, fmt.Errorf("%w: String name const index %d", ErrUnknownOpcode, nameConst)
	}
	strFn, err := vm.readGlobalConst(keyRef, uint32(nameConst)) // throws ReferenceError if String is unbound — as `String(x)` would
	if err != nil {
		return value.Undefined, err
	}
	if vm.stringCtorRef != 0 && strFn.IsFunction() && strFn.Ref() == vm.stringCtorRef && !x.IsSymbol() {
		return vm.toStringValueInline(x)
	}
	return vm.call1(strFn, value.Undefined, x)
}

// numCall computes `Number(x)` as a value for the OpNumCall fold, resolving the global "Number" (const-pool index nameConst) on every call. While it is the intrinsic %Number% and x is not a BigInt, it equals ToNumber(x) (toNumberErr), skipping the constructor call frame. A Symbol needs no guard (toNumberErr throws as Number(symbol) does); a BigInt diverges (Number(bigint) does not throw) and takes the real call. Backs OpNumCall and SvcNumCall. Mirrors strCall.
func (vm *VM) numCall(x value.Value, nameConst uint16) (value.Value, error) {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return value.Undefined, fmt.Errorf("%w: Number name const index %d", ErrUnknownOpcode, nameConst)
	}
	numFn, err := vm.readGlobalConst(keyRef, uint32(nameConst)) // throws ReferenceError if Number is unbound — as `Number(x)` would
	if err != nil {
		return value.Undefined, err
	}
	if vm.numberCtorRef != 0 && numFn.IsFunction() && numFn.Ref() == vm.numberCtorRef && !x.IsBigInt() {
		n, lerr := vm.toNumberErr(x)
		if lerr != nil {
			return value.Undefined, lerr
		}
		return value.Number(n), nil
	}
	return vm.call1(numFn, value.Undefined, x)
}

// smallIntStrRef returns the canonical (pinned, interned) string cell ref for a small integer
// number, or ok=false when f is out of cache range. String(-0) is "0", so -0 hits slot 0 —
// float64(0) == -0 under IEEE compare. A cache slot fills lazily on first use; an intern OOM
// just reports a miss and the caller allocates as before.
func (vm *VM) smallIntStrRef(f float64) (uint32, bool) {
	n := int(f)
	if float64(n) != f || n < 0 || n >= len(vm.smallIntStrs) {
		return 0, false
	}
	if vm.smallIntStrs[n] == 0 {
		ref, err := vm.internPropKey(strconv.Itoa(n))
		if err != nil {
			return 0, false
		}
		vm.smallIntStrs[n] = ref
	}
	return vm.smallIntStrs[n], true
}

// toNumberErr is the fallible ToNumber: ToPrimitive(number) then convert. Mirrors toNumber, but
// ToNumber(symbol) is a TypeError.
func (vm *VM) toNumberErr(v value.Value) (float64, error) {
	p, err := vm.toPrimitiveErr(v, hintNumber)
	if err != nil {
		return 0, err
	}
	if p.IsSymbol() {
		return 0, vm.throwType("Cannot convert a Symbol value to a number")
	}
	if p.IsBigInt() { // ToNumber(BigInt) is a TypeError (use Number(bigint) for the explicit conversion)
		return 0, vm.throwType("Cannot convert a BigInt value to a number")
	}
	return vm.toNumber(p), nil
}

// toObject implements ToObject: an object-like value passes through; null/undefined throw a
// TypeError; a primitive is boxed into a fresh wrapper object with the matching prototype (so
// inherited members resolve). Used by OpToObject for the `with` binding object.
func (vm *VM) toObject(v value.Value) (value.Value, error) {
	if v.IsObjectLike() {
		return v, nil
	}
	if v == value.Null || v == value.Undefined {
		return value.Undefined, vm.throwType("Cannot convert undefined or null to object")
	}
	var proto uint32
	switch {
	case v.IsString():
		proto = vm.stringProto
	case v.IsNumber():
		proto = vm.numberProto
	case v.IsBool():
		proto = vm.boolProto
	case v.IsSymbol():
		proto = vm.symbolProto
	case v.IsBigInt():
		proto = vm.bigintProto
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if proto != 0 {
		vm.writeU32(obj.Ref(), value.ObjProtoOff, proto)
	}
	if err := vm.setBoxedPrimitive(obj.Ref(), v); err != nil {
		return value.Undefined, err
	}
	return obj, nil
}

// SetPrimitive boxes a primitive into an object: it makes obj a boxed primitive wrapping prim.
// A non-object target is a no-op. Host constructors (Number/Boolean/String, invoked via `new`)
// use it to populate the object the engine allocated.
func (vm *VM) SetPrimitive(obj, prim value.Value) error {
	if !obj.IsObjectLike() {
		return nil
	}
	return vm.setBoxedPrimitive(obj.Ref(), prim)
}
