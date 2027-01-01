package runtime

// The Reflect builtin — the function-application and object-introspection methods, each a thin
// wrapper over the engine's existing internal methods. Reflect differs from the Object.* equivalents
// in two ways the tests lean on: it throws a TypeError when the target is not an object, and its
// mutators (defineProperty / deleteProperty / set / setPrototypeOf / preventExtensions) RETURN a
// boolean success rather than throwing. Object.defineProperty and Reflect.defineProperty share one
// core (defineFromDesc) so they agree on every accept/reject decision, including the Module Namespace
// exotic's [[DefineOwnProperty]] rule.

import (
	"github.com/samyfodil/warp/internal/value"
)

// installReflect creates the Reflect namespace object and binds it as a global.
func (vm *VM) installReflect() error {
	r, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(r, map[string]HostFunc{
		"get":                      reflectGetFn,
		"set":                      hostReflectSet,
		"has":                      reflectHasFn,
		"deleteProperty":           hostReflectDeleteProperty,
		"defineProperty":           reflectDefinePropertyFn,
		"getOwnPropertyDescriptor": reflectGetOwnPropertyDescriptorFn, // like Object's but throws on a non-object target
		"ownKeys":                  reflectOwnKeysFn,
		"getPrototypeOf":           reflectGetPrototypeOfFn,
		"setPrototypeOf":           hostReflectSetPrototypeOf,
		"isExtensible":             reflectIsExtensibleFn,
		"preventExtensions":        reflectPreventExtensionsFn,
		"apply":                    hostReflectApply,
		"construct":                hostReflectConstruct,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(r.Ref(), map[string]int{
		"get": 2, "set": 3, "has": 2, "deleteProperty": 2, "defineProperty": 3, "getOwnPropertyDescriptor": 2,
		"ownKeys": 1, "getPrototypeOf": 1, "setPrototypeOf": 2, "isExtensible": 1, "preventExtensions": 1,
		"apply": 3, "construct": 2,
	}); err != nil {
		return err
	}
	if err := vm.setToStringTag(r.Ref(), "Reflect"); err != nil { // Reflect[@@toStringTag] = "Reflect"
		return err
	}
	return vm.DefineGlobal("Reflect", r)
}

// reflectTarget validates that the first argument is an object (the Reflect-method requirement),
// returning its ref or a TypeError.
func (vm *VM) reflectTarget(args []value.Value, method string) (uint32, value.Value, error) {
	t := arg(args, 0)
	if !t.IsObjectLike() {
		return 0, value.Undefined, vm.throwType("Reflect." + method + " called on non-object")
	}
	return t.Ref(), t, nil
}

func hostReflectGet(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, t, err := vm.reflectTarget(args, "get")
	if err != nil {
		return value.Undefined, err
	}
	keyRef, ok := vm.stringKeyRef(arg(args, 1))
	if !ok {
		if keyRef, err = vm.propKeyOfInline(arg(args, 1)); err != nil {
			return value.Undefined, err
		}
	}
	receiver := t
	if len(args) >= 3 {
		receiver = args[2]
	}
	return vm.readMember(receiver, ref, keyRef)
}

func hostReflectSet(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "set")
	if err != nil {
		return value.Undefined, err
	}
	keyRef, err := vm.propKeyOf(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	receiver := vm.refValue(ref) // Receiver defaults to the target when the 4th arg is absent
	if len(args) > 3 {
		receiver = args[3]
	}
	ok, err := vm.setWithReceiver(vm.refValue(ref), keyRef, arg(args, 2), receiver)
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(ok), nil
}

func hostReflectHas(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "has")
	if err != nil {
		return value.Undefined, err
	}
	keyRef, name, ok := vm.internedHasKey(arg(args, 1))
	if !ok {
		if keyRef, name, err = vm.propKeyArg(arg(args, 1)); err != nil {
			return value.Undefined, err
		}
	}
	has, err := vm.hasPropertyRef(ref, keyRef, name)
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(has), nil
}

func hostReflectDeleteProperty(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "deleteProperty")
	if err != nil {
		return value.Undefined, err
	}
	keyRef, err := vm.propKeyOf(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	if vm.isPrivateSymRef(keyRef) {
		return value.Bool(vm.privateSymDelete(vm.refValue(ref), keyRef)), nil
	}
	if t, h, ok := vm.proxyParts(ref); ok { // a proxy's deleteProperty trap can throw — propagate it
		deleted, perr := vm.proxyDelete(t, h, keyRef)
		return value.Bool(deleted), perr
	}
	return value.Bool(vm.deleteProp(ref, keyRef)), nil
}

func hostReflectDefineProperty(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "defineProperty")
	if err != nil {
		return value.Undefined, err
	}
	keyRef, name, err := vm.propKeyArg(arg(args, 1)) // ToPropertyKey precedes ToPropertyDescriptor (spec order)
	if err != nil {
		return value.Undefined, err
	}
	ok, err := vm.defineFromDesc(ref, keyRef, name, arg(args, 2)) // a non-object Attributes throws inside
	if err != nil {
		return value.Undefined, err
	}
	return value.Bool(ok), nil
}

func hostReflectOwnKeys(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "ownKeys")
	if err != nil {
		return value.Undefined, err
	}
	keys, err := vm.allOwnKeys(ref)
	if err != nil {
		return value.Undefined, err
	}
	return vm.valueArray(keys)
}

// allOwnKeys is proxy-aware [[OwnPropertyKeys]] as a Go slice (ownKeys trap for proxies, the ordinary
// ownKeyList otherwise). Shared by Reflect.ownKeys and callers needing the raw key list (Iterator.zipKeyed).
func (vm *VM) allOwnKeys(ref uint32) ([]value.Value, error) {
	if t, h, ok := vm.proxyParts(ref); ok {
		return vm.proxyOwnKeys(t, h)
	}
	return vm.ownKeyList(ref)
}

func hostReflectGetPrototypeOf(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "getPrototypeOf")
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(ref); ok {
		return vm.proxyGetProto(t, h)
	}
	if p := vm.readU32(ref, value.ObjProtoOff); p != 0 {
		return vm.refValue(p), nil
	}
	return value.Null, nil
}

// hostReflectGetOwnPropertyDescriptor is Object.getOwnPropertyDescriptor gated by the Reflect target
// check: a non-object target throws a TypeError (Object's version would ToObject-coerce it).
func hostReflectGetOwnPropertyDescriptor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if _, _, err := vm.reflectTarget(args, "getOwnPropertyDescriptor"); err != nil {
		return value.Undefined, err
	}
	return hostGetOwnPropertyDescriptor(vm, value.Undefined, args)
}

func hostReflectSetPrototypeOf(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "setPrototypeOf")
	if err != nil {
		return value.Undefined, err
	}
	if proto := arg(args, 1); proto != value.Null && !proto.IsObjectLike() {
		// proto-type validation precedes [[SetPrototypeOf]] and is a hard throw (not a false result)
		return value.Undefined, vm.protoNotObject(proto)
	}
	if t, h, ok := vm.proxyParts(ref); ok {
		b, perr := vm.proxySetProto(t, h, arg(args, 1))
		return value.Bool(b), perr
	}
	// Reuse Object.setPrototypeOf's logic (incl. the non-extensible reject); Reflect turns its throw into false.
	if _, err := hostSetPrototypeOf(vm, value.Undefined, args); err != nil {
		if _, ok := err.(*ThrownError); ok {
			return value.False, nil
		}
		return value.Undefined, err
	}
	return value.True, nil
}

func hostReflectIsExtensible(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "isExtensible")
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(ref); ok {
		b, e := vm.proxyIsExtensible(t, h)
		return value.Bool(b), e
	}
	return value.Bool(vm.isExtensible(ref)), nil
}

func hostReflectPreventExtensions(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	ref, _, err := vm.reflectTarget(args, "preventExtensions")
	if err != nil {
		return value.Undefined, err
	}
	if t, h, ok := vm.proxyParts(ref); ok {
		b, e := vm.proxyPreventExtensions(t, h)
		return value.Bool(b), e
	}
	vm.preventExtensions(ref)
	return value.True, nil
}

func hostReflectApply(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	fn := arg(args, 0)
	if !fn.IsFunction() {
		return value.Undefined, vm.forwardNonFunction("Function.prototype.apply", fn)
	}
	list, err := vm.createListFromArrayLike(arg(args, 2))
	if err != nil {
		return value.Undefined, err
	}
	return vm.forwardCall(fn, arg(args, 1), list)
}

// forwardNonFunction is V8's TypeError for forwarding builtin method (Function.prototype.call or
// apply) asked to call fn, which is no function.
func (vm *VM) forwardNonFunction(method string, fn value.Value) error {
	var kind string
	switch fn {
	case value.Undefined:
		kind = "undefined"
	case value.Null:
		kind = "null"
	default:
		kind = vm.typeName(fn)
		if kind == value.TypeNameObject {
			kind = "an " + kind
		} else {
			kind = "a " + kind
		}
	}
	return vm.typeErr(method + " was called on " + vm.NoSideEffectsToString(fn) + ", which is " + kind + " and not a function")
}

// notConstructor is V8's kNotConstructor for v.
func (vm *VM) notConstructor(v value.Value) error {
	return vm.throwType(vm.NoSideEffectsToString(v) + " is not a constructor")
}

func hostReflectConstruct(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	fn := arg(args, 0)
	if !vm.isConstructor(fn) {
		return value.Undefined, vm.notConstructor(fn)
	}
	newTarget := fn
	if len(args) >= 3 {
		newTarget = args[2]
		if !vm.isConstructor(newTarget) {
			return value.Undefined, vm.notConstructor(newTarget)
		}
	}
	list, err := vm.createListFromArrayLike(arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	mark := vm.holdRoots(list...) // held for the call, as forwardCall holds its arguments
	vm.hostLifted++               // a forwarding builtin's last act, as forwardCall
	res, err := vm.construct(fn, list, newTarget)
	vm.hostLifted--
	vm.releaseRoots(mark)
	if err != nil {
		return res, err
	}
	return res, vm.constructedFor(res, fn, newTarget)
}

// spreadArgList reads an array-like argumentsList into a Go slice (Reflect.apply/construct). A nullish
// or non-array list is treated as empty.
// createListFromArrayLike is the spec CreateListFromArrayLike(obj): a non-object throws a TypeError;
// otherwise it reads "length" via [[Get]]+ToLength and then each integer index via [[Get]] (so an
// arguments object, a typed array, or any array-like works, and getter/length errors propagate).
// Used for the arguments list of Function.prototype.apply, Reflect.apply, and Reflect.construct.
func (vm *VM) createListFromArrayLike(v value.Value) ([]value.Value, error) {
	if !v.IsObjectLike() {
		return nil, vm.throwType("CreateListFromArrayLike called on non-object")
	}
	lenV, err := vm.getMember(v.Ref(), "length")
	if err != nil {
		return nil, err
	}
	n, err := vm.toLengthErr(lenV)
	if err != nil {
		return nil, err
	}
	// n is ToLength(obj.length), up to 2^53-1, from a plain object the arena cap does not govern.
	// Reserving or looping on it either dies on the Go heap (a fatal out-of-memory no try/catch
	// contains) or hangs, so the count itself is refused with a RangeError, as node does.
	if n > maxArgListLen {
		return nil, vm.throwRange("too many arguments in function call")
	}
	// The elements read so far live in Go alone while the next index's getter runs, and where the
	// caller lets JS collect (an object spread reading a proxy's ownKeys result) that getter can, so
	// each is held (closeRoots) until the list is complete.
	mark := vm.holdRoots()
	defer vm.releaseRoots(mark)
	out := make([]value.Value, 0, n)
	for i := int64(0); i < n; i++ {
		el, err := vm.idxGet(v.Ref(), i)
		if err != nil {
			return nil, err
		}
		out = append(out, el)
		vm.holdRoots(el)
	}
	return out, nil
}

// maxArgListLen bounds an argument list built from an array-like: above any real call (node accepts
// 100,000 and throws at 1,000,000), so the allocation and the loop are bounded by a constant.
const maxArgListLen = 250000

func (vm *VM) spreadArgList(list value.Value) []value.Value {
	if !list.IsObjectLike() {
		return nil
	}
	elems := vm.arrayElements(list.Ref())
	if elems == 0 {
		return nil
	}
	n := vm.readU32(elems, value.ElemLengthOff)
	out := make([]value.Value, n)
	for i := uint32(0); i < n; i++ {
		out[i] = vm.elemAt(elems, i)
	}
	return out
}

// valueArray builds a fresh JS array holding the given values.
func (vm *VM) valueArray(vals []value.Value) (value.Value, error) {
	arr, err := vm.newArray(uint32(len(vals)))
	if err != nil {
		return value.Undefined, err
	}
	if elems := vm.arrayElements(arr.Ref()); elems != 0 {
		for lo := 0; lo < len(vals); {
			hi, err := vm.pollBlockAt(lo, len(vals))
			if err != nil {
				return value.Undefined, err
			}
			for i, v := range vals[lo:hi] {
				vm.setElemAt(elems, uint32(lo+i), v)
			}
			lo = hi
		}
	}
	return arr, nil
}

// hasPropertyRef is [[HasProperty]] for an already-interned key (string or symbol): walk the
// prototype chain (plus array index/length on the way), diverting to a Proxy link's has trap.
func (vm *VM) hasPropertyRef(objRef, keyRef uint32, name string) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		_, _, _, found := vm.privateSymEntry(objRef, keyRef)
		return found, nil
	}
	for p := objRef; p != 0; p = vm.readU32(p, value.ObjProtoOff) {
		if t, h, ok := vm.proxyParts(p); ok { // a proxy (receiver, nested target, or ancestor): its has trap
			return vm.proxyHas(t, h, keyRef)
		}
		if vm.anyDeferredNs { // [[HasProperty]] consults GetModuleExportsList — see readMember on the guard
			if err := vm.deferredTouch(p, keyRef); err != nil {
				return false, err
			}
		}
		if name != "" { // the exotic cases: an index or length name
			if elems := vm.arrayElements(p); elems != 0 {
				if name == "length" {
					return true, nil
				}
				if idx, ok := canonicalIndexString(name); ok {
					if idx < vm.readU32(elems, value.ElemCapOff) && idx < vm.readU32(elems, value.ElemLengthOff) {
						if !vm.rawSlot(elems, idx).IsMissing() {
							return true, nil // own dense present (not a hole)
						}
						// a hole at this level — fall through (ownEntry won't have it; continue up the chain)
					}
					// a sparse-tail index (cap <= idx < length) is a stored entry, found by ownEntry below
				}
			} else if dict := vm.arrayDict(p); dict != 0 { // sparse (dictionary) array
				if name == "length" {
					return true, nil
				}
				if idx, ok := canonicalIndexString(name); ok && vm.dictHas(dict, idx) {
					return true, nil // own present index
				}
				// an absent index — fall through (ownEntry won't have it; continue up the chain)
			}
			if ta := vm.typedArrayParts(p); ta != 0 { // integer-indexed exotic [[HasProperty]]
				if idx, ok := canonicalIndexString(name); ok {
					return !vm.taDetached(ta) && idx < vm.taLength(ta), nil // a numeric index is never inherited
				}
				if _, ok := canonicalNumericIndex(name); ok {
					return false, nil // "-0"/"1.5"/"NaN"… : absent, and not looked up on the prototype
				}
			}
			if n, ok := vm.boxedStringUnitLen(p); ok { // String exotic: indexed chars + length own
				if name == "length" {
					return true, nil
				}
				if idx, ok := canonicalIndexString(name); ok && int(idx) < n {
					return true, nil
				}
			}
		}
		if _, _, _, found := vm.ownEntry(p, keyRef); found {
			return true, nil
		}
	}
	return false, nil
}

// defineFromDesc is the shared ToPropertyDescriptor + [[DefineOwnProperty]] core for
// Object.defineProperty (throws on a rejected define) and Reflect.defineProperty (returns false). It
// returns (ok, err): err is a genuine throw that BOTH surfaces (Attributes is not an object, or the
// descriptor is invalid — accessor+data, a non-function get/set); ok=false with err=nil is a rejected
// define (incompatible redefine, a new property on a non-extensible object, or a Module Namespace
// rejection); ok=true means the property was installed (or a namespace no-op confirmed). The caller has
// already checked the TARGET is an object, and — because ToPropertyKey precedes ToPropertyDescriptor —
// has already coerced the key; the descriptor's own object check belongs here, one step later.
func (vm *VM) defineFromDesc(objRef, keyRef uint32, name string, desc value.Value) (bool, error) {
	d, err := vm.toDescFields(desc) // proxy-aware: a proxy descriptor's fields are read via its get trap
	if err != nil {
		return false, err
	}
	return vm.defineFromFields(objRef, keyRef, name, d)
}

// defineFromFields is [[DefineOwnProperty]] over an ALREADY-converted descriptor record — the second
// half of defineFromDesc, called directly by Object.defineProperties, which must convert every
// descriptor before defining any. A proxy target's trap takes a descriptor OBJECT, so the record is
// materialized back through FromPropertyDescriptor; every other target consumes the record directly.
func (vm *VM) defineFromFields(objRef, keyRef uint32, name string, d descFields) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return vm.privateSymDefine(objRef, keyRef, d)
	}
	if t, h, ok := vm.proxyParts(objRef); ok {
		// Hand the proxy the RECORD; it builds the object only if a trap exists to receive it
		// (proxyDefineOwnPropertyWith), and forwards the record itself to the target otherwise.
		return vm.proxyDefineOwnPropertyWith(t, h, keyRef, value.Undefined, &d)
	}
	return vm.defineOwnDesc(objRef, keyRef, name, d)
}

// defineOwnDesc is [[DefineOwnProperty]] given an already-parsed descriptor (descFields), dispatching the
// TypedArray / Module Namespace / Array exotic rules before the ordinary path. Split out of defineFromDesc
// so CreateDataProperty over array indices (the Array.prototype result builders) can build the descriptor
// directly — no per-element descriptor object.
func (vm *VM) defineOwnDesc(objRef, keyRef uint32, name string, d descFields) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return vm.privateSymDefine(objRef, keyRef, d)
	}
	if vm.taGetterKey(keyRef) {
		vm.noteTALength(objRef) // even a define that fails or changes nothing: set-only is the safe side
	}
	// A DEFERRED Module Namespace's [[DefineOwnProperty]] reaches `? O.[[GetOwnProperty]](P)` for a
	// non-symbol-like key, which evaluates the module. (The define itself then still fails — a namespace
	// admits no mutation — but the evaluation is the observable part.)
	if err := vm.deferredTouch(objRef, keyRef); err != nil {
		return false, err
	}
	if handled, ok, err := vm.defineDataAccessorAttrs(objRef, keyRef, d); handled {
		return ok, err
	}
	if err := vm.realizeDataAccessor(objRef, keyRef); err != nil {
		return false, err
	}
	// Integer-Indexed exotic [[DefineOwnProperty]]: a canonical-numeric-index key on a TypedArray sets
	// the element (or is rejected) — it never becomes an ordinary property.
	if ta := vm.typedArrayParts(objRef); ta != 0 {
		if idx, ok := canonicalNumericIndex(name); ok {
			return vm.typedArrayDefineIndex(ta, idx, d)
		}
	}
	// Module Namespace: a string key follows the exotic [[DefineOwnProperty]] rule (no mutation, only
	// a same-state confirm succeeds). A symbol key falls through to ordinary, where validateRedefine
	// handles the non-configurable Symbol.toStringTag and a new symbol on the non-extensible object.
	if vm.isNamespace(objRef) && !vm.isSymbolKey(keyRef) {
		return vm.namespaceStringDefine(objRef, keyRef, d)
	}
	// Array exotic [[DefineOwnProperty]] (9.4.2.4): "length" → ArraySetLength; an array index stores in
	// the dense vector with its own per-slot attributes. An accessor on an index falls through to the
	// ordinary named path.
	if elems := vm.arrayElements(objRef); elems != 0 {
		if name == "length" {
			return vm.arraySetLength(objRef, elems, d)
		}
		if idx, isIdx := canonicalIndexString(name); isIdx {
			extend := idx >= vm.readU32(elems, value.ElemLengthOff)
			// An index that already lives as an ORDINARY NAMED property (an accessor evicted from the
			// dense store, or a data property beyond the dense ceiling) is redefined via the named path
			// below — re-materialising a dense slot here would shadow it (and skip validateRedefine /
			// accessor↔data conversion).
			_, _, _, hasNamed := vm.ownEntry(objRef, keyRef)
			// Defining a property that does NOT exist needs an extensible array; growing the length
			// additionally needs the length writable. A HOLE below length is equally a creation.
			present := hasNamed || vm.densePresent(elems, idx)
			if !present && !vm.isExtensible(objRef) {
				return false, nil
			}
			if extend && !vm.arrayLengthWritable(elems) {
				return false, nil
			}
			if !d.hasGet && !d.hasSet && idx < maxDenseElems && !hasNamed {
				// DATA descriptor in the dense region. isNew = the property does not currently exist
				// (extends the array, or is a hole within the backed/sparse region) — its unspecified
				// attributes then default to false. Computed BEFORE materialising the slot, which would
				// make it look present.
				isNew := !present
				// Materialise the dense slot when the index extends the array (idx >= length) OR lies in
				// the un-backed interior of a pre-sized sparse array (idx >= cap, e.g. a new Array(5)
				// index): defineElem operates on the dense store, so the slot must physically exist or the
				// write lands past cap and is unreadable. materializeDenseSlot grows + hole-fills +
				// extends length with NO [[Set]] semantics — a define never consults the proto chain.
				if extend || idx >= vm.readU32(elems, value.ElemCapOff) {
					if err := vm.materializeDenseSlot(objRef, elems, idx); err != nil {
						return false, err
					}
					// The store may have transitioned the array to sparse-dictionary elements (a large gap):
					// then the define belongs in the dict, not the (now discarded) dense vector.
					if dict := vm.arrayDict(objRef); dict != 0 {
						return vm.defineDictElem(objRef, dict, idx, d, isNew)
					}
					elems = vm.arrayElements(objRef) // a grow repoints the elements cell
				}
				return vm.defineElem(elems, idx, d, isNew)
			}
			// ACCESSOR descriptor (the dense store can't hold a getter/setter), or a data descriptor
			// beyond the dense ceiling: store the index as an ORDINARY NAMED property. A dense element
			// already at this index must be EVICTED to a hole so the named accessor isn't shadowed by
			// the read fast paths — but a non-configurable dense element can't be redefined (reject).
			if idx < maxDenseElems && vm.densePresent(elems, idx) {
				elFlags := vm.elemFlags(elems, idx)
				if elFlags&value.PropConfigurable == 0 {
					return false, nil
				}
				elVal := vm.elemAt(elems, idx)
				vm.setElemAt(elems, idx, value.Hole) // evict from the dense store
				// Re-materialise the element as a named DATA entry carrying its attributes, so the redefine
				// below sees an existing property and RETAINS the unspecified [[Enumerable]]/[[Configurable]]
				// (ValidateAndApplyPropertyDescriptor) — without this the new accessor/data prop would wrongly
				// default them to false.
				if err := vm.appendProp(objRef, keyRef, elVal, elFlags); err != nil {
					return false, err
				}
			}
			if extend {
				// The define below may install an accessor or a descriptor rather than a plain
				// slot value, so this cannot claim a plain store at slot idx.
				vm.growElemLength(elems, idx+1, false)
			}
			// fall through to the ordinary named-property define, which installs "idx" (accessor or
			// data) with the descriptor's attributes and runs validateRedefine against any prior entry.
		}
	}
	// Sparse (dictionary) array exotic [[DefineOwnProperty]]: same rules as the dense case, but the index
	// lives in the TagArrayDict (data descriptors) — accessors still evict to an ordinary named property.
	if dict := vm.arrayDict(objRef); dict != 0 {
		if name == "length" {
			return vm.arraySetLength(objRef, dict, d)
		}
		if idx, isIdx := canonicalIndexString(name); isIdx {
			extend := idx >= vm.readU32(dict, value.ADLengthOff)
			if extend && (!vm.arrayLengthWritable(dict) || !vm.isExtensible(objRef)) {
				return false, nil
			}
			_, _, _, hasNamed := vm.ownEntry(objRef, keyRef)
			if !d.hasGet && !d.hasSet && !hasNamed {
				isNew := extend || !vm.dictHas(dict, idx)
				if extend {
					vm.writeU32(dict, value.ADLengthOff, idx+1)
				}
				return vm.defineDictElem(objRef, dict, idx, d, isNew)
			}
			// Accessor descriptor (a dict slot can't hold a getter/setter), or an index already living as a
			// named entry: evict any dict data entry to a named property so the accessor isn't shadowed by
			// the dict read fast path, then fall through to the ordinary named-property define.
			if elVal, flags, found := vm.dictGet(dict, idx); found {
				if flags&value.PropConfigurable == 0 {
					return false, nil
				}
				vm.dictDelete(dict, idx)
				if err := vm.appendProp(objRef, keyRef, elVal, flags); err != nil {
					return false, err
				}
			}
			if extend {
				vm.writeU32(dict, value.ADLengthOff, idx+1)
			}
		}
	}
	// Mapped Arguments exotic [[DefineOwnProperty]]: a redefine of a currently-mapped index reconciles
	// the [[ParameterMap]] after the ordinary define (an accessor or non-writable redefine breaks the
	// alias; a data value writes the binding through the shared box, handled by defineOwnProp below).
	mappedBox := vm.argMappedBox(objRef, keyRef)
	var mappedIdx uint32
	if mappedBox != 0 {
		mappedIdx, _ = canonicalIndexString(vm.mem.ReadString(keyRef))
	} else if ok, done, err := vm.defineAbsent(objRef, keyRef, d); done {
		return ok, err
	}
	// Reject an illegal redefine of an existing non-configurable property → false (Object throws).
	if rerr := vm.validateRedefine(objRef, keyRef, d); rerr != nil {
		if _, isThrow := rerr.(*ThrownError); isThrow {
			return false, nil
		}
		return false, rerr
	}
	// A String exotic object's "length" and in-range index are not ordinary properties: they are
	// answered by StringGetOwnProperty and are non-configurable and non-writable, so validateRedefine
	// above has already rejected every descriptor that would CHANGE one. A descriptor that survives is
	// by definition a no-op — writing an ordinary entry for it would append a DUPLICATE key that
	// getOwnPropertyNames then lists twice and propertyIsEnumerable reads instead of the exotic one.
	if _, isStrOwn := vm.boxedStringOwnValue(objRef, keyRef); isStrOwn {
		return true, nil
	}
	// A sloppy function's caller or arguments is non-configurable, non-writable data to a define: one
	// validateRedefine let through changes nothing.
	if eCell, eOff, flags, found := vm.ownEntry(objRef, keyRef); found && vm.legacyEntry(eCell, eOff, flags) {
		return true, nil
	}
	// A new property on a non-extensible object is rejected.
	if _, _, _, found := vm.ownEntry(objRef, keyRef); !found && !vm.isExtensible(objRef) {
		return false, nil
	}

	if d.hasGet || d.hasSet {
		getter, setter := value.Undefined, value.Undefined
		flags := uint32(0)
		if eCell, eOff, fl, found := vm.ownEntry(objRef, keyRef); found {
			flags = fl
			if fl&value.PropAccessor != 0 {
				acc := vm.entryPayload(eCell, eOff)
				getter, setter = vm.accessorGetter(acc), vm.accessorSetter(acc)
			}
		}
		if d.hasGet {
			getter = d.getter
		}
		if d.hasSet {
			setter = d.setter
		}
		flags = applyAttrBool(d.hasEnum, d.enumerable, flags, value.PropEnumerable)
		flags = applyAttrBool(d.hasConfig, d.configurable, flags, value.PropConfigurable)
		if err := vm.defineAccessor(objRef, keyRef, getter, setter, flags); err != nil {
			return false, err
		}
		if mappedBox != 0 { // redefined as an accessor: storage is now an accessor cell, not the shared box
			vm.argUnmap(objRef, mappedIdx)
		}
		return true, nil
	}

	val, flags, found := vm.getOwnProp(objRef, keyRef)
	if !found { // a brand-new data property defaults [[Value]] to undefined (not the zero Value)
		val, flags = value.Undefined, 0
	} else if flags&value.PropAccessor != 0 && (d.hasValue || d.hasWritable) {
		// Accessor → DATA conversion (the descriptor carries a value/writable, so it is a data
		// descriptor): drop the accessor (the box currently holds the accessor cell), default
		// value=undefined and writable=false, preserving only enumerable/configurable. A *generic*
		// descriptor (only enumerable/configurable) on an accessor leaves it an accessor — the box's
		// accessor-cell ref and the PropAccessor flag round-trip unchanged below.
		val = value.Undefined
		flags &^= value.PropAccessor | value.PropWritable
	}
	if d.hasValue {
		val = d.value
	}
	flags = applyAttrBool(d.hasWritable, d.writable, flags, value.PropWritable)
	flags = applyAttrBool(d.hasEnum, d.enumerable, flags, value.PropEnumerable)
	flags = applyAttrBool(d.hasConfig, d.configurable, flags, value.PropConfigurable)
	if err := vm.defineOwnProp(objRef, keyRef, val, flags); err != nil {
		return false, err
	}
	// A mapped data index: defineOwnProp already wrote the (shared) binding box. If the redefine made it
	// non-writable, the alias must break — give the index its own box and drop it from the ParameterMap.
	if mappedBox != 0 && flags&value.PropWritable == 0 {
		vm.argDetachBox(objRef, keyRef)
		vm.argUnmap(objRef, mappedIdx)
	}
	return true, nil
}

// defineAbsent is the ordinary [[DefineOwnProperty]] of a key objRef has no own entry for (and no
// String exotic own property): the object extensible, a new property with the descriptor's attributes, the
// absent ones false (ValidateAndApplyPropertyDescriptor step 2). One lookup answers what the
// redefine checks, the legacy and extensibility probes and the define would each look up again.
// done is false for a key objRef has, which the full path defines.
func (vm *VM) defineAbsent(objRef, keyRef uint32, d descFields) (ok, done bool, err error) {
	if _, _, _, found := vm.ownEntry(objRef, keyRef); found {
		return false, false, nil
	}
	if _, isStrOwn := vm.boxedStringOwnValue(objRef, keyRef); isStrOwn {
		return false, false, nil
	}
	if !vm.isExtensible(objRef) {
		return false, true, nil
	}
	flags := applyAttrBool(d.hasEnum, d.enumerable, 0, value.PropEnumerable)
	flags = applyAttrBool(d.hasConfig, d.configurable, flags, value.PropConfigurable)
	if d.hasGet || d.hasSet {
		getter, setter := value.Undefined, value.Undefined
		if d.hasGet {
			getter = d.getter
		}
		if d.hasSet {
			setter = d.setter
		}
		if err := vm.defineAccessor(objRef, keyRef, getter, setter, flags); err != nil {
			return false, true, err
		}
		return true, true, nil
	}
	val := value.Undefined
	if d.hasValue {
		val = d.value
	}
	flags = applyAttrBool(d.hasWritable, d.writable, flags, value.PropWritable)
	if err := vm.appendProp(objRef, keyRef, val, flags); err != nil {
		return false, true, err
	}
	return true, true, nil
}

// namespaceStringDefine applies the Module Namespace [[DefineOwnProperty]] rule for a string key: a
// define succeeds only when it requests no change to the existing export's fixed shape ({writable,
// enumerable, !configurable} data, value unchanged). It never mutates — exports are read-only from
// outside. A non-export key, or any requested change, is rejected.
//
// Step 2 is `? O.[[GetOwnProperty]](P)`, a real call whose [[Get]] throws a ReferenceError while the
// export is in its TDZ, so a define aimed at an uninitialized export throws before any same-state
// comparison (nsOwnPropertyGuard).
func (vm *VM) namespaceStringDefine(objRef, keyRef uint32, d descFields) (bool, error) {
	if err := vm.nsOwnPropertyGuard(objRef, keyRef); err != nil {
		return false, err
	}
	cur, _, found := vm.getOwnProp(objRef, keyRef)
	if !found {
		return false, nil
	}
	switch {
	case d.hasConfig && d.configurable: // exports are non-configurable
		return false, nil
	case d.hasEnum && !d.enumerable: // exports are enumerable
		return false, nil
	case d.hasGet || d.hasSet: // exports are data properties, not accessors
		return false, nil
	case d.hasWritable && !d.writable: // exports report writable:true
		return false, nil
	case d.hasValue && !vm.sameValue(d.value, cur): // the live binding can't be reassigned via define
		return false, nil
	}
	return true, nil
}

// createDataProperty is CreateDataProperty(O, P, V): define an own enumerable, writable, configurable
// data property and report success. Proxy-aware (routes through [[DefineOwnProperty]], so a throwing
// defineProperty trap propagates) and respects an existing non-configurable property (returns false,
// no throw).
//
// It takes a descriptor RECORD, not an object: the spec hands a Property Descriptor record straight to
// [[DefineOwnProperty]]. Parsing a heap descriptor object through ToPropertyDescriptor would HasProperty
// "get"/"set" up to Object.prototype, so `Object.prototype.set = function(){}` made every object
// literal key throw. defineFromFields consumes the record and materializes an object only for a Proxy
// trap.
func (vm *VM) createDataProperty(objRef, keyRef uint32, name string, v value.Value) (bool, error) {
	return vm.defineFromFields(objRef, keyRef, name, dataDescriptor(v))
}

// deletePropertyKey is O.[[Delete]](P), proxy-aware: a proxy's deleteProperty trap may throw, which
// propagates; an ordinary object's delete cannot throw.
func (vm *VM) deletePropertyKey(objRef, keyRef uint32) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return vm.privateSymDelete(vm.refValue(objRef), keyRef), nil
	}
	return vm.targetDeleteResult(objRef, keyRef)
}
