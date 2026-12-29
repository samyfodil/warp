package runtime

import (
	"errors"
	"math/big"
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The object operations an embedder calls, V8's Object API: each is the operation a script's own
// syntax or builtin performs, run by the code that runs it.

// ObjectGet is o[key] (V8's Object::Get): a primitive o reads through its wrapper's prototype.
func (vm *VM) ObjectGet(o, key value.Value) (value.Value, error) { return vm.getIndexValue(o, key) }

// ObjectSet is o[key] = v in strict code (V8's Object::Set): a write that fails throws.
func (vm *VM) ObjectSet(o, key, v value.Value) error { return vm.setIndexValue(o, key, v, true) }

// ObjectHas is key in o (V8's Object::Has): o not an object throws the in operator's TypeError.
func (vm *VM) ObjectHas(o, key value.Value) (bool, error) { return vm.inValue(key, o) }

// ObjectDelete is delete o[key] in strict code (V8's Object::Delete): a delete that fails throws.
func (vm *VM) ObjectDelete(o, key value.Value) error {
	_, err := vm.deleteIndexValue(o, key, true)
	return err
}

// ArrayPush is Array.prototype.push.call(a, ...xs).
func (vm *VM) ArrayPush(a value.Value, xs ...value.Value) error {
	_, err := hostArrayPush(vm, a, xs)
	return err
}

// DenseElement is a[i] when a is an array and i one of its present dense elements, which [[Get]]
// reads with no lookup that could run code; ok false otherwise (a hole, past the length, sparse,
// another object).
func (vm *VM) DenseElement(a value.Value, i int64) (value.Value, bool) {
	if !a.IsObjectLike() || uint64(i) >= 1<<32 {
		return value.Undefined, false
	}
	elems := vm.arrayElements(a.Ref())
	if elems == 0 || uint32(i) >= vm.readU32(elems, value.ElemLengthOff) || !vm.densePresent(elems, uint32(i)) {
		return value.Undefined, false
	}
	return vm.elemAt(elems, uint32(i)), true
}

// SetDenseElement is a[i] = x when a is an array whose [[Set]] at i is the store of a plain dense
// element within the capacity it has (denseCreateData): no setter or proxy can run and nothing is
// allocated. ok false otherwise, with nothing done.
func (vm *VM) SetDenseElement(a value.Value, i int64, x value.Value) bool {
	if !a.IsObjectLike() || uint64(i) >= 1<<32 {
		return false
	}
	arr := a.Ref()
	elems := vm.arrayElements(arr)
	if elems == 0 || uint32(i) >= vm.readU32(elems, value.ElemCapOff) || !vm.denseCreateData(arr, i) {
		return false
	}
	idx, length := uint32(i), vm.readU32(elems, value.ElemLengthOff)
	for j := length; j < idx; j++ {
		vm.setElemAt(elems, j, value.Hole)
	}
	vm.setElemAt(elems, idx, x)
	if idx >= length {
		vm.growElemLength(elems, idx+1, true)
	}
	return true
}

// ArrayLength is the length of the array a; ok false when a is no array.
func (vm *VM) ArrayLength(a value.Value) (uint32, bool) {
	if !a.IsObjectLike() {
		return 0, false
	}
	elems := vm.arrayElements(a.Ref())
	if elems == 0 {
		return 0, false
	}
	return vm.readU32(elems, value.ElemLengthOff), true
}

// ArrayShift is Array.prototype.shift.call(a).
func (vm *VM) ArrayShift(a value.Value) (value.Value, error) { return hostArrayShift(vm, a, nil) }

// LengthOf is LengthOfArrayLike(o) as Array.prototype's methods read it (V8's Array::Length for an
// array): o through ToObject, an array's or a typed array's own length, else ToLength(o.length).
func (vm *VM) LengthOf(o value.Value) (int64, error) {
	_, n, err := vm.seqLen(o)
	return n, err
}

// ObjectGetPrototype is Object.getPrototypeOf(o) (V8's Object::GetPrototypeV2).
func (vm *VM) ObjectGetPrototype(o value.Value) (value.Value, error) {
	return hostGetPrototypeOf(vm, value.Undefined, []value.Value{o})
}

// OrdinaryPrototype is ObjectGetPrototype of an object that is no proxy, whose [[GetPrototypeOf]]
// runs no code: its prototype, or null. ok false for a proxy or a primitive.
func (vm *VM) OrdinaryPrototype(o value.Value) (value.Value, bool) {
	if !o.IsObjectLike() {
		return value.Undefined, false
	}
	if _, _, ok := vm.proxyParts(o.Ref()); ok {
		return value.Undefined, false
	}
	if p := vm.readU32(o.Ref(), value.ObjProtoOff); p != 0 {
		return vm.refValue(p), true
	}
	return value.Null, true
}

// ObjectSetPrototype is Object.setPrototypeOf(o, proto) (V8's Object::SetPrototypeV2).
func (vm *VM) ObjectSetPrototype(o, proto value.Value) error {
	_, err := hostSetPrototypeOf(vm, value.Undefined, []value.Value{o, proto})
	return err
}

// ObjectCreate is Object.create(proto): proto an object or null, undefined for the current realm's
// %Object.prototype%.
func (vm *VM) ObjectCreate(proto value.Value) (value.Value, error) {
	if proto == value.Undefined {
		proto = vm.refValue(vm.objectProto)
	}
	return hostObjectCreate(vm, value.Undefined, []value.Value{proto})
}

// SetFunctionMeta gives the function f its own length and then its name, both configurable only, as
// V8's Function::New gives them from the function's SharedFunctionInfo.
func (vm *VM) SetFunctionMeta(f, name value.Value, length float64) error {
	if err := vm.setFuncLength(f.Ref(), length); err != nil {
		return err
	}
	return vm.defineOwnProp(f.Ref(), vm.nameKeyRef(), name, value.PropConfigurable)
}

// SetFunctionLength is SetFunctionLength(f, length): f's own length, configurable only.
func (vm *VM) SetFunctionLength(f value.Value, length float64) error {
	return vm.setFuncLength(f.Ref(), length)
}

// MakeConstructorLazy is MakeConstructor(f) for a host function owning only its length and name, as
// a FunctionTemplate's instance is born: the prototype is made when first observed, as V8 makes a
// function's (FuncFlagLazyTail), not at birth.
func (vm *VM) MakeConstructorLazy(f value.Value) error {
	cell := vm.objInternal(f.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindHost ||
		vm.readU32(f.Ref(), value.ObjCountOff) != 2 || vm.readU32(cell, value.FuncFlagsOff)&value.FuncFlagLazyMeta != 0 {
		return vm.MakeConstructor(f)
	}
	vm.writeU32(cell, value.FuncFlagsOff, vm.readU32(cell, value.FuncFlagsOff)|value.FuncFlagLazyTail)
	return nil
}

// MakeAPIConstructor is MakeConstructor(f) for a host function as V8 makes an API function of a
// FunctionTemplate, with the sloppy function map: after its length and name, its own arguments and
// caller (read-only data, null unless it is running), then its prototype.
func (vm *VM) MakeAPIConstructor(f value.Value) error {
	if cell := vm.lazyFuncCell(f.Ref(), value.FuncFlagLazyMeta); cell != 0 {
		if err := vm.materializeFuncMeta(f.Ref(), cell); err != nil {
			return err
		}
	}
	if err := vm.installLegacyFunctionAccessors(f.Ref()); err != nil {
		return err
	}
	return vm.MakeConstructor(f)
}

// MakeConstructor is MakeConstructor(f): f's own prototype, writable only, an ordinary object of the
// current realm whose own constructor, writable and configurable, is f.
func (vm *VM) MakeConstructor(f value.Value) error {
	proto, err := vm.ObjectCreate(value.Undefined)
	if err != nil {
		return err
	}
	if err := vm.defineOwnProp(proto.Ref(), vm.ctorKeyRef(), f, value.PropWritable|value.PropConfigurable); err != nil {
		return err
	}
	return vm.defineOwnProp(f.Ref(), vm.protoKeyRef(), proto, value.PropWritable)
}

// ObjectNewWith is V8's Object::New(isolate, prototype_or_null, names, values, length): an object of
// proto (an object or null, undefined for the current realm's %Object.prototype%) born with room for
// len(keys) properties, keys[i] holding vals[i] as an enumerable, configurable and writable data
// property, a key given twice its last value. A plain key (isPlainKey) is appended in place; any
// other is defined as CreateDataProperty defines it.
func (vm *VM) ObjectNewWith(proto value.Value, keys, vals []value.Value) (value.Value, error) {
	p := vm.objectProto
	if proto.IsObjectLike() {
		p = proto.Ref()
	} else if proto != value.Undefined {
		p = 0
	}
	obj, err := vm.newObjectCap(len(keys))
	if err != nil {
		return value.Undefined, err
	}
	ref := obj.Ref()
	vm.writeU32(ref, value.ObjProtoOff, p)
	for i, k := range keys {
		if vm.isPlainKey(k) && !slices.Contains(keys[:i], k) {
			if err := vm.appendProp(ref, k.Ref(), vals[i], value.DefaultDataAttrs); err != nil {
				return value.Undefined, err
			}
			continue
		}
		keyRef, name, err := vm.propKeyArg(k)
		if err != nil {
			return value.Undefined, err
		}
		if _, err := vm.createDataProperty(ref, keyRef, name, vals[i]); err != nil {
			return value.Undefined, err
		}
	}
	return obj, nil
}

// PropertyDescriptor is a property descriptor (V8's PropertyDescriptor): the Has fields say which
// of the others it carries.
type PropertyDescriptor struct {
	Value, Get, Set                                                       value.Value
	Writable, Enumerable, Configurable                                    bool
	HasValue, HasWritable, HasGet, HasSet, HasEnumerable, HasConfigurable bool
}

// CopyDataProperties is the abstract operation CopyDataProperties(target, source, « »), what
// `{ ...source }` runs (opSpread), for an embedder.
func (vm *VM) CopyDataProperties(target, source value.Value) error {
	if !target.IsObjectLike() {
		return vm.throwType("CopyDataProperties called on non-object")
	}
	if vm.spreadKernel(target, source) {
		return nil
	}
	return vm.opSpread(target, source, nil)
}

// DefineOwnProperty is Object.defineProperty(o, key, desc) (V8's Object::DefineProperty): a define
// that fails throws V8's TypeError for why.
func (vm *VM) DefineOwnProperty(o, key value.Value, d PropertyDescriptor) error {
	if !o.IsObjectLike() {
		return vm.throwType("Object.defineProperty called on non-object")
	}
	keyRef, name, err := vm.propKeyArg(key)
	if err != nil {
		return err
	}
	ok, err := vm.defineFromFields(o.Ref(), keyRef, name, descFields{
		hasValue: d.HasValue, hasWritable: d.HasWritable, hasGet: d.HasGet, hasSet: d.HasSet,
		hasEnum: d.HasEnumerable, hasConfig: d.HasConfigurable,
		value: d.Value, getter: d.Get, setter: d.Set,
		writable: d.Writable, enumerable: d.Enumerable, configurable: d.Configurable,
	})
	if err != nil {
		return err
	}
	if !ok {
		return vm.defineFailure(o.Ref(), keyRef)
	}
	return nil
}

// IsArray is Array.isArray(v): a proxy answers for its target, and a revoked one throws.
func (vm *VM) IsArray(v value.Value) (bool, error) { return vm.isArray(v) }

// HasOwnPropertyQuiet is Object.prototype.hasOwnProperty.call(o, key) where answering runs no code
// and throws nothing (V8's JSReceiver::HasOwnProperty of a JSObject): o an object that is no proxy
// and no module namespace, key a symbol or a string. ok is false for any other.
func (vm *VM) HasOwnPropertyQuiet(o, key value.Value) (has, ok bool) {
	if !o.IsObjectLike() {
		return false, false
	}
	ref := o.Ref()
	if _, _, proxy := vm.proxyParts(ref); proxy {
		return false, false
	}
	if vm.readU32(ref, value.ObjFlagsOff)&(value.ObjModuleNamespace|value.ObjDeferredNamespace) != 0 {
		return false, false
	}
	if key.IsSymbol() {
		_, _, _, found := vm.ownEntry(ref, key.Ref())
		return found, true
	}
	keyRef, name, ok := vm.internedHasKey(key)
	if !ok {
		return false, false
	}
	return vm.hasOwnPropRef(ref, keyRef, name), true
}

// PropertyIsEnumerableQuiet is Object.prototype.propertyIsEnumerable.call(o, key) where answering runs
// no code and throws nothing (V8's JSReceiver::GetOwnPropertyAttributes of a JSObject): o an object
// that is no proxy and no module namespace, key a symbol or a string. ok is false for any other.
func (vm *VM) PropertyIsEnumerableQuiet(o, key value.Value) (is, ok bool) {
	if !o.IsObjectLike() || !key.IsString() && !key.IsSymbol() {
		return false, false
	}
	ref := o.Ref()
	if _, _, proxy := vm.proxyParts(ref); proxy {
		return false, false
	}
	if vm.readU32(ref, value.ObjFlagsOff)&(value.ObjModuleNamespace|value.ObjDeferredNamespace) != 0 {
		return false, false
	}
	args := [1]value.Value{key}
	res, err := hostPropertyIsEnumerable(vm, o, args[:])
	return res == value.True, err == nil
}

// OwnDataQuiet is o[key] where key names a data property among o's own entries, read with no code run:
// o an object that is no proxy and no module namespace, key a symbol or a string that is no canonical
// numeric one. ok is false for any other, and for an accessor, an element or a key o does not own.
func (vm *VM) OwnDataQuiet(o, key value.Value) (v value.Value, ok bool) {
	if !o.IsObjectLike() {
		return value.Undefined, false
	}
	ref := o.Ref()
	if _, _, proxy := vm.proxyParts(ref); proxy {
		return value.Undefined, false
	}
	if vm.readU32(ref, value.ObjFlagsOff)&(value.ObjModuleNamespace|value.ObjDeferredNamespace) != 0 {
		return value.Undefined, false
	}
	var keyRef uint32
	switch {
	case key.IsSymbol():
		keyRef = key.Ref()
	case key.IsString():
		if keyRef, _, ok = vm.internedHasKey(key); !ok {
			return value.Undefined, false
		}
	default:
		return value.Undefined, false
	}
	cell, off, flags, found := vm.ownEntry(ref, keyRef)
	if !found || flags&value.PropAccessor != 0 {
		return value.Undefined, false
	}
	return vm.entryValue(cell, off), true
}

// ObjectProtoToStringQuiet is Object.prototype.toString.call(o) where answering runs no code and
// throws nothing (V8's Object::ObjectProtoToString with no @@toStringTag getter to call): o an object
// that is no proxy, whose @@toStringTag, if it has one, is a data property found before any proxy or
// module namespace on its prototype chain. ok is false for any other.
func (vm *VM) ObjectProtoToStringQuiet(o value.Value) (s string, ok bool) {
	if !o.IsObjectLike() || vm.symToStringTag == 0 {
		return "", false
	}
	for ref := o.Ref(); ref != 0; ref = vm.readU32(ref, value.ObjProtoOff) {
		if _, _, proxy := vm.proxyParts(ref); proxy {
			return "", false
		}
		if vm.readU32(ref, value.ObjFlagsOff)&(value.ObjModuleNamespace|value.ObjDeferredNamespace) != 0 {
			return "", false
		}
		cell, off, flags, found := vm.ownEntry(ref, vm.symToStringTag)
		if !found {
			continue
		}
		if flags&value.PropAccessor != 0 {
			return "", false
		}
		if tag, isStr := vm.StringContent(vm.entryValue(cell, off)); isStr {
			return "[object " + tag + "]", true
		}
		break
	}
	return vm.builtinToStringTag(o), true
}

// builtinToStringTag is what Object.prototype.toString answers for the object o when no string
// @@toStringTag names it: its builtin tag, from the internal slots it has.
func (vm *VM) builtinToStringTag(o value.Value) string {
	ref := o.Ref()
	var tag uint8
	if cell := vm.objInternal(ref); cell != 0 {
		tag = vm.mem.Cell(mem.Ref(cell)).Tag
	}
	switch {
	case tag == value.TagElements || tag == value.TagArrayDict:
		return "[object Array]"
	case tag == value.TagArguments:
		return "[object Arguments]"
	case o.IsFunction():
		return "[object Function]"
	case vm.hasErrorData(ref):
		return "[object Error]"
	case tag == value.TagDate:
		return "[object Date]"
	case tag == value.TagRegExp:
		return "[object RegExp]"
	case tag == value.TagPrimitive:
		prim, _ := vm.boxedPrimitive(ref)
		switch {
		case prim.IsBool():
			return "[object Boolean]"
		case prim.IsNumber():
			return "[object Number]"
		case prim.IsString():
			return "[object String]"
		}
	}
	return "[object Object]"
}

// IsArrayBufferView is ArrayBuffer.isView(v) (V8's Value::IsArrayBufferView).
func (vm *VM) IsArrayBufferView(v value.Value) bool {
	res, err := arrayBufferIsViewFn(vm, value.Undefined, []value.Value{v})
	return err == nil && res == value.True
}

// TypeOf is typeof v.
func (vm *VM) TypeOf(v value.Value) string { return vm.typeName(v) }

// ToNumberOrThrow is ToNumber(v), as unary plus: a Symbol or a BigInt throws, as an object's
// conversion may.
func (vm *VM) ToNumberOrThrow(v value.Value) (float64, error) { return vm.toNumberErr(v) }

// ToStringOrThrow is ToString(v): a Symbol throws, as an object's conversion may.
func (vm *VM) ToStringOrThrow(v value.Value) (string, error) { return vm.toStringErr(v) }

// ToPrimitive is ToPrimitive(v) with no hint (V8's Value::ToPrimitive): an object's
// Symbol.toPrimitive is called with "default", else its valueOf then its toString.
func (vm *VM) ToPrimitive(v value.Value) (value.Value, error) {
	return vm.toPrimitiveErr(v, hintDefault)
}

// ToNumeric is ToNumeric(v) (V8's Value::ToNumeric): a BigInt stays one, anything else is
// ToNumber(v). A Symbol throws, as an object's conversion may.
func (vm *VM) ToNumeric(v value.Value) (value.Value, error) { return vm.toNumeric(v) }

// LessThan is a < b (V8's Object::LessThan).
func (vm *VM) LessThan(a, b value.Value) (bool, error) { return vm.relational(bytecode.OpLt, a, b) }

// GreaterThan is a > b (V8's Object::GreaterThan).
func (vm *VM) GreaterThan(a, b value.Value) (bool, error) { return vm.relational(bytecode.OpGt, a, b) }

// LessThanOrEqual is a <= b (V8's Object::LessThanOrEqual).
func (vm *VM) LessThanOrEqual(a, b value.Value) (bool, error) {
	return vm.relational(bytecode.OpLte, a, b)
}

// GreaterThanOrEqual is a >= b (V8's Object::GreaterThanOrEqual).
func (vm *VM) GreaterThanOrEqual(a, b value.Value) (bool, error) {
	return vm.relational(bytecode.OpGte, a, b)
}

// DescriptiveString is String(v): a Symbol is "Symbol(desc)", anything else its ToString.
func (vm *VM) DescriptiveString(v value.Value) (string, error) {
	if v.IsSymbol() {
		s, err := hostSymbolToString(vm, v, nil)
		if err != nil {
			return "", err
		}
		return vm.toString(s), nil
	}
	return vm.toStringErr(v)
}

// NewDate is new Date(ms) in the current realm.
func (vm *VM) NewDate(ms float64) (value.Value, error) {
	o, err := vm.ObjectCreate(vm.refValue(vm.dateProto))
	if err != nil {
		return value.Undefined, err
	}
	c, err := vm.mem.Alloc(value.TagDate, value.DateBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.setObjInternal(o.Ref(), uint32(c))
	vm.setDateValue(uint32(c), timeClip(ms))
	return o, nil
}

// DateValue is a Date's time value; ok is false for anything else.
func (vm *VM) DateValue(v value.Value) (ms float64, ok bool) {
	if !v.IsObjectLike() {
		return 0, false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagDate {
		return 0, false
	}
	return vm.dateValue(cell), true
}

// NewBigInt is the BigInt z.
func (vm *VM) NewBigInt(z *big.Int) (value.Value, error) { return vm.newBigInt(z) }

// BigIntOf is BigInt(v): an integral Number, a numeric string or a boolean as a BigInt.
func (vm *VM) BigIntOf(v value.Value) (value.Value, error) { return vm.toBigInt(v) }

// NewSymbol is Symbol(desc).
func (vm *VM) NewSymbol(desc string) (value.Value, error) {
	d, err := vm.AllocString(desc)
	if err != nil {
		return value.Undefined, err
	}
	return vm.newSymbol(d)
}

// wellKnownSymbolNames are the well-known symbols, Symbol's own symbol-valued properties.
var wellKnownSymbolNames = []string{"iterator", "asyncIterator", "toPrimitive", "toStringTag", "hasInstance", "unscopables",
	"isConcatSpreadable", "species", "match", "matchAll", "replace", "search", "split", "dispose", "asyncDispose"}

// WellKnownSymbol is the well-known symbol Symbol[name] (Symbol.iterator for "iterator"); ok is false
// for a name that is none.
func (vm *VM) WellKnownSymbol(name string) (sym value.Value, ok bool, err error) {
	if !slices.Contains(wellKnownSymbolNames, name) {
		return value.Undefined, false, nil
	}
	sym, err = vm.wellKnownSymbol(name)
	return sym, true, err
}

// Construct is Reflect.construct(ctor, args, newTarget).
func (vm *VM) Construct(ctor value.Value, args []value.Value, newTarget value.Value) (value.Value, error) {
	if !vm.isConstructor(ctor) {
		return value.Undefined, vm.notConstructor(ctor)
	}
	if !vm.isConstructor(newTarget) {
		return value.Undefined, vm.notConstructor(newTarget)
	}
	res, err := vm.construct(ctor, args, newTarget)
	if err != nil {
		return res, err
	}
	return res, vm.constructedFor(res, ctor, newTarget)
}

// GlobalLexical reads the script-level let, const or class binding name: bound is false when there is
// none, and one still in its temporal dead zone throws.
func (vm *VM) GlobalLexical(name string) (v value.Value, bound bool, err error) {
	if !vm.hasGlobalLexical(name) {
		return value.Undefined, false, nil
	}
	v, err = vm.readGlobalFrom(vm.globalLexicalObj, name)
	return v, true, err
}

// NewPromiseCapability is NewPromiseCapability(%Promise%): a pending promise and the functions that
// resolve and reject it.
func (vm *VM) NewPromiseCapability() (promise, resolve, reject value.Value, err error) {
	c, err := vm.newPromiseCapability(vm.promiseCtor)
	if err != nil {
		return value.Undefined, value.Undefined, value.Undefined, err
	}
	return c.promise, c.resolve, c.reject, nil
}

// IterableToArray is [...v]: an array of every value v's iterator yields.
func (vm *VM) IterableToArray(v value.Value) (value.Value, error) {
	arr, err := vm.NewArrayFromValues(nil)
	if err != nil {
		return value.Undefined, err
	}
	defer vm.releaseRoots(vm.holdRoots(arr))
	return arr, vm.ForOf(v, func(x value.Value) error { return vm.opAppendElem(arr, x) })
}

// holdRoots keeps vals alive across the script a Go caller runs while it holds them, until
// releaseRoots of the mark it returns.
func (vm *VM) holdRoots(vals ...value.Value) int {
	n := len(vm.closeRoots)
	for _, v := range vals {
		vm.holdRoot(v)
	}
	return n
}

// A heldRoot is a value of closeRoots and the host call depth it was held at (unwindHost).
type heldRoot struct {
	v     value.Value
	depth int
}

func (vm *VM) holdRoot(v value.Value) {
	vm.closeRoots = append(vm.closeRoots, heldRoot{v, vm.hostCallDepth})
}

// releaseRoots ends the holdRoots that returned mark, and every one made since.
func (vm *VM) releaseRoots(mark int) { vm.closeRoots = vm.closeRoots[:mark] }

// ForOf is for (const x of v) fn(x): an error from fn closes the iterator and is returned.
func (vm *VM) ForOf(v value.Value, fn func(value.Value) error) error {
	return vm.ForOfMoving(v, 0, 0, 0, fn)
}

// ForOfNamed is ForOf of the expression a host function renders as name: a v with no callable
// @@iterator throws V8's "<name> is not iterable", as V8 names the iterable at its call site.
func (vm *VM) ForOfNamed(v value.Value, name string, fn func(value.Value) error) error {
	return vm.forOf(v, errSite{name: name}, 0, 0, 0, fn)
}

// ForOfMoving is ForOf run by a host function: its newest host frame moves to site atIter to get the
// iterator, to atNext for each step and to atClose to close it, as V8 shows a for-of loop's parts at
// their own positions. A zero site leaves the frame where it is.
func (vm *VM) ForOfMoving(v value.Value, atIter, atNext, atClose uint32, fn func(value.Value) error) error {
	return vm.forOf(v, errSite{}, atIter, atNext, atClose, fn)
}

func (vm *VM) forOf(v value.Value, s errSite, atIter, atNext, atClose uint32, fn func(value.Value) error) error {
	vm.moveHostFrameTo(atIter)
	iter, next, err := vm.getIteratorRecordAt(v, s)
	if err != nil {
		return err
	}
	defer vm.releaseRoots(vm.holdRoots(iter, next))
	cb := vm.goCallbackState()
	for {
		if err := vm.poll(); err != nil {
			return err
		}
		vm.moveHostFrameTo(atNext)
		x, done, err := vm.iterBindStep(iter, next, false)
		if err != nil || done {
			return err
		}
		vm.countGoCallback(&cb)
		err = fn(x)
		vm.leaveGoCallback(&cb)
		if err != nil {
			vm.moveHostFrameTo(atClose)
			if errors.Is(err, ErrBreak) {
				return vm.iterClose(iter)
			}
			vm.iterCloseThrowCompletion(iter)
			return err
		}
	}
}

// ErrBreak, returned by a ForOf callback, ends the loop as `break` does: the iterator is closed with
// a normal completion, so a throw from its return() propagates.
var ErrBreak = errors.New("break")

// ForIn is for (const key in v) fn(key): the statement's snapshot of the enumerable string keys of v
// and its prototype chain (enumKeys), each visited only if still there when it comes up
// (forInAlive). ErrBreak from fn ends the loop; another error ends it and is returned.
func (vm *VM) ForIn(v value.Value, fn func(key value.Value) error) error {
	keys, err := vm.enumKeys(v)
	if err != nil {
		return err
	}
	defer vm.releaseRoots(vm.holdRoots(keys, v))
	n, _ := vm.ArrayLength(keys)
	cb := vm.goCallbackState()
	for i := uint32(0); i < n; i++ {
		if err := vm.poll(); err != nil {
			return err
		}
		key := vm.arrayElementAt(keys.Ref(), vm.arrayElements(keys.Ref()), i)
		alive, err := vm.forInAlive(key, v)
		if err != nil {
			return err
		}
		if alive != value.True {
			continue
		}
		vm.countGoCallback(&cb)
		err = fn(key)
		vm.leaveGoCallback(&cb)
		if err != nil {
			if errors.Is(err, ErrBreak) {
				return nil
			}
			return err
		}
	}
	return nil
}

// moveHostFrameTo is MoveHostFrame for a site that is not zero.
func (vm *VM) moveHostFrameTo(site uint32) {
	if site != 0 {
		vm.MoveHostFrame(site)
	}
}

// NewFinalizationRegistry is a FinalizationRegistry whose cleanup callback is cb, for the embedder's
// own use: an object with no prototype that no script reaches.
func (vm *VM) NewFinalizationRegistry(cb value.Value) (value.Value, error) {
	o, err := vm.ObjectCreate(value.Null)
	if err != nil {
		return value.Undefined, err
	}
	return o, vm.initFinRegistry(o.Ref(), cb)
}

// FinalizationRegistryRegister is registry.register(target, held).
func (vm *VM) FinalizationRegistryRegister(registry, target, held value.Value) error {
	_, err := hostFinRegRegister(vm, registry, []value.Value{target, held})
	return err
}

// IsNativeError reports whether v has an [[ErrorData]] slot (V8's Value::IsNativeError, Error.isError).
func (vm *VM) IsNativeError(v value.Value) bool { return v.IsObjectLike() && vm.hasErrorData(v.Ref()) }

// BoxedPrimitive is the primitive a Number, String, Boolean, Symbol or BigInt object wraps (V8's
// NumberObject::ValueOf and its kin); ok is false for anything else.
func (vm *VM) BoxedPrimitive(v value.Value) (prim value.Value, ok bool) {
	if !v.IsObjectLike() || v.IsFunction() {
		return value.Undefined, false
	}
	return vm.boxedPrimitive(v.Ref())
}

// FunctionKind reports whether the function v is a generator function and whether it is async (V8's
// Value::IsGeneratorFunction and Value::IsAsyncFunction); both are false for anything not written as
// one in JS.
func (vm *VM) FunctionKind(v value.Value) (generator, async bool) {
	if !v.IsFunction() {
		return false, false
	}
	cell := vm.objInternal(v.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return false, false
	}
	fp := vm.protoRef(vm.readU32(cell, value.FuncTargetOff))
	return fp.IsGenerator, fp.IsAsync
}

// IsSharedArrayBuffer reports whether v is a SharedArrayBuffer (V8's Value::IsSharedArrayBuffer).
func (vm *VM) IsSharedArrayBuffer(v value.Value) bool {
	_, ok := vm.SharedArrayBufferHandle(v)
	return ok
}

// PropertyFilter is V8's PropertyFilter: the bits that leave keys out of OwnPropertyNames.
type PropertyFilter uint32

// V8's PropertyFilter bits.
const (
	OnlyWritable     PropertyFilter = 1
	OnlyEnumerable   PropertyFilter = 2
	OnlyConfigurable PropertyFilter = 4
	SkipStrings      PropertyFilter = 8
	SkipSymbols      PropertyFilter = 16
)

// OwnPropertyNames is V8's Object::GetPropertyNames(KeyCollectionMode::kOwnOnly, filter, index
// filter): o's own keys in [[OwnPropertyKeys]] order, but those filter leaves out, and its array
// indices when skipIndices; a proxy's come from its ownKeys trap, their attributes, when filter asks
// about them, from its getOwnPropertyDescriptor trap.
func (vm *VM) OwnPropertyNames(o value.Value, filter PropertyFilter, skipIndices bool) ([]value.Value, error) {
	if !o.IsObjectLike() {
		return nil, vm.throwType("OwnPropertyNames on a primitive")
	}
	if keys, ok := vm.ordinaryOwnNames(o.Ref(), filter, skipIndices); ok {
		return keys, nil
	}
	keys, err := vm.allOwnKeys(o.Ref())
	if err != nil {
		return nil, err
	}
	defer vm.releaseRoots(vm.holdRoots(keys...)) // a proxy's getOwnPropertyDescriptor trap runs script while Go holds them
	out := keys[:0:0]
	for _, k := range keys {
		name, isString := vm.StringContent(k)
		if isString && (filter&SkipStrings != 0 || skipIndices && isIndexName(name)) || !isString && filter&SkipSymbols != 0 {
			continue
		}
		if filter&(OnlyWritable|OnlyEnumerable|OnlyConfigurable) != 0 {
			keyRef, err := vm.propKeyOf(k)
			if err != nil {
				return nil, err
			}
			desc, err := vm.ownDescriptorResult(o.Ref(), keyRef)
			if err != nil {
				return nil, err
			}
			if desc == value.Undefined {
				continue
			}
			if has, w := vm.descGet(desc, "writable"); filter&OnlyWritable != 0 && has && w == value.False {
				continue
			}
			if _, e := vm.descGet(desc, "enumerable"); filter&OnlyEnumerable != 0 && !vm.toBoolean(e) {
				continue
			}
			if _, c := vm.descGet(desc, "configurable"); filter&OnlyConfigurable != 0 && !vm.toBoolean(c) {
				continue
			}
		}
		out = append(out, k)
	}
	return out, nil
}

// OwnPropertyDescriptor is V8's Object::GetOwnPropertyDescriptor: the complete descriptor object of
// o's own property key (a proxy's from its getOwnPropertyDescriptor trap, checked against its
// target), or undefined when o has none. key goes through ToPropertyKey.
func (vm *VM) OwnPropertyDescriptor(o, key value.Value) (value.Value, error) {
	if !o.IsObjectLike() {
		return value.Undefined, vm.throwType("OwnPropertyDescriptor on a primitive")
	}
	keyRef, err := vm.propKeyOf(key)
	if err != nil {
		return value.Undefined, err
	}
	return vm.ownDescriptorResult(o.Ref(), keyRef)
}

// DescriptorFields reads a complete descriptor object OwnPropertyDescriptor made: its value, or its
// get and set for an accessor, and its attributes.
func (vm *VM) DescriptorFields(desc value.Value) (val, get, set value.Value, accessor, writable, enumerable, configurable bool) {
	_, val = vm.descGet(desc, "value")
	hasGet, g := vm.descGet(desc, "get")
	hasSet, s := vm.descGet(desc, "set")
	_, w := vm.descGet(desc, "writable")
	_, e := vm.descGet(desc, "enumerable")
	_, c := vm.descGet(desc, "configurable")
	return val, g, s, hasGet || hasSet, vm.toBoolean(w), vm.toBoolean(e), vm.toBoolean(c)
}

// ordinaryOwnNames is OwnPropertyNames of an object whose own properties are its entries (entriesOnly,
// no namespace), or of a dense array when skipIndices leaves out its elements: filter reads each
// entry's attributes, as V8's key accumulator reads property details, with no descriptor made and no
// lazy data property's getter run. ok is false for any other object, for an index key the order would
// sort first, and for a legacy entry.
func (vm *VM) ordinaryOwnNames(ref uint32, filter PropertyFilter, skipIndices bool) (keys []value.Value, ok bool) {
	elems := vm.arrayElements(ref)
	if elems == 0 && !vm.entriesOnly(ref) || vm.isNamespace(ref) {
		return nil, false
	}
	if elems != 0 {
		if !skipIndices {
			return nil, false
		}
		// After its indices, an array's own string keys start with "length": writable as the array
		// keeps it, neither enumerable nor configurable.
		if filter&(SkipStrings|OnlyEnumerable|OnlyConfigurable) == 0 && (filter&OnlyWritable == 0 || vm.arrayLengthWritable(elems)) {
			keys = append(keys, value.NewString(vm.lengthKey))
		}
	}
	ok = true
	var syms []value.Value
	vm.forEachEntry(ref, func(cell uint32, eOff int, name uint32) bool {
		flags := vm.readU32(cell, eOff+value.PropFlagsOff)
		if !isOwnProperty(flags) {
			return true
		}
		if vm.legacyEntry(cell, eOff, flags) {
			ok = false
			return false
		}
		sym := vm.isSymbolKey(name)
		if !sym && isIndexName(vm.mem.ViewString(name)) {
			ok = skipIndices
			return ok
		}
		switch {
		case sym && filter&SkipSymbols != 0, !sym && filter&SkipStrings != 0,
			filter&OnlyWritable != 0 && flags&(value.PropAccessor|value.PropWritable) == 0,
			filter&OnlyEnumerable != 0 && flags&value.PropEnumerable == 0,
			filter&OnlyConfigurable != 0 && flags&value.PropConfigurable == 0:
			return true
		}
		if sym {
			syms = append(syms, value.NewSymbol(name))
		} else {
			keys = append(keys, value.NewString(name))
		}
		return true
	})
	if !ok {
		return nil, false
	}
	return append(keys, syms...), true
}

// entriesOnly reports whether all of ref's own properties are its entries: an ordinary object, or one
// whose internal cell, as a Date's, a Map's or a RegExp's, adds no own property of its own.
func (vm *VM) entriesOnly(ref uint32) bool {
	cell := vm.objInternal(ref)
	if cell == 0 {
		return true
	}
	switch vm.mem.Cell(mem.Ref(cell)).Tag {
	case value.TagDate, value.TagRegExp, value.TagMapTable, value.TagSetTable, value.TagWeakMapTable,
		value.TagWeakSetTable, value.TagPromise, value.TagArrayBuffer, value.TagDataView:
		return true
	case value.TagPrimitive:
		_, str := vm.boxedStringUnitLen(ref)
		return !str
	}
	return false
}

// isIndexName reports whether name is an array index: the canonical string of an integer below 2^32-1.
func isIndexName(name string) bool {
	_, ok := canonicalIndexString(name)
	return ok
}

// TypedArrayName is the typed array v's [[TypedArrayName]] ("Uint8Array", ...), "" for anything else.
func (vm *VM) TypedArrayName(v value.Value) string {
	if !v.IsObjectLike() {
		return ""
	}
	ta := vm.typedArrayParts(v.Ref())
	if ta == 0 {
		return ""
	}
	return taCodecs[vm.readU32(ta, value.TAKindOff)].name
}
