package runtime

import (
	"sort"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Proxy. A Proxy is an exotic object whose internal cell (TagProxy) holds {target, handler}; every
// fundamental operation on it is diverted to a handler "trap" (or, when the trap is absent, forwarded
// to the target's ordinary internal method). The divert is a thin guard at each opcode handler and
// each introspection host-builtin: `if t,h,ok := vm.proxyParts(ref); ok { return vm.proxyXxx(...) }`,
// so the non-proxy path is unchanged. The trap call is an ordinary host-to-JS re-entry (vm.Call), and
// each trap runs the spec invariants against the real target before returning.

// proxyParts reports whether objRef is a Proxy and, if so, its target and handler refs (handler 0 ==
// revoked). The two-word check (internal cell tagged TagProxy) is the proxy test every guard uses.
func (vm *VM) proxyParts(objRef uint32) (target, handler uint32, ok bool) {
	cell := vm.objInternal(objRef)
	if cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagProxy {
		return vm.readU32(cell, value.ProxyTargetOff), vm.readU32(cell, value.ProxyHandlerOff), true
	}
	return 0, 0, false
}

// newProxy builds a Proxy over target with handler (both must be objects). The result wraps as
// KindFunction when target is callable (so typeof / call dispatch see a callable), else KindObject.
// The proxy object carries no [[Prototype]] of its own — every access is intercepted and forwarded.
func (vm *VM) newProxy(target, handler value.Value) (value.Value, error) {
	if !target.IsObjectLike() || !handler.IsObjectLike() {
		return value.Undefined, vm.throwType("Cannot create proxy with a non-object as target or handler")
	}
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, 0) // a proxy has no own prototype chain
	cell, err := vm.mem.Alloc(value.TagProxy, value.ProxyBodySize)
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(cell, value.ProxyTargetOff, target.Ref())
	vm.writeU32(cell, value.ProxyHandlerOff, handler.Ref())
	vm.setObjInternal(obj.Ref(), cell)
	vm.anyProxy = true // arms the chain-walk gate in forInAlive
	if target.IsFunction() {
		return value.NewFunction(obj.Ref()), nil
	}
	return value.NewObject(obj.Ref()), nil
}

// getTrap reads the named trap off the handler: a revoked handler (ref 0) throws; an absent trap
// (null/undefined) returns Undefined (the caller forwards to the target); anything else must be
// callable.
func (vm *VM) getTrap(handlerRef uint32, name string) (value.Value, error) {
	if handlerRef == 0 {
		return value.Undefined, vm.throwType("Cannot perform '" + name + "' on a proxy that has been revoked")
	}
	nameRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	trap, err := vm.readMember(value.NewObject(handlerRef), handlerRef, nameRef)
	if err != nil {
		return value.Undefined, err
	}
	if trap == value.Null {
		trap = value.Undefined
	}
	if trap != value.Undefined && !trap.IsFunction() {
		return value.Undefined, vm.throwType("'" + name + "' on proxy: trap is not a function")
	}
	return trap, nil
}

// keyValue rebuilds the String/Symbol value for an interned property key — the form a trap receives.
func (vm *VM) keyValue(keyRef uint32) value.Value {
	if vm.isSymbolKey(keyRef) {
		return value.NewSymbol(keyRef)
	}
	return value.NewString(keyRef)
}

// keyNameForArray is the array-aware name string for a key ("" for a symbol, so array index/length
// checks are skipped).
func (vm *VM) keyNameForArray(keyRef uint32) string { return vm.keyIndexName(keyRef) }

// ── target ordinary internal methods (array-aware forwards used when a trap is absent) ───────────

func (vm *VM) targetGet(targetRef, keyRef uint32, receiver value.Value) (value.Value, error) {
	if vm.arrayElements(targetRef) != 0 && !vm.isSymbolKey(keyRef) {
		return vm.getMember(targetRef, vm.mem.ReadString(keyRef)) // array length/index
	}
	return vm.readMember(receiver, targetRef, keyRef)
}

func (vm *VM) targetSet(targetRef, keyRef uint32, v value.Value) (bool, error) {
	if vm.isSymbolKey(keyRef) {
		return vm.setPropResult(targetRef, keyRef, v)
	}
	if vm.internedKey(keyRef) && vm.keyIndexName(keyRef) == "" {
		return vm.setMemberRefResult(targetRef, keyRef, v)
	}
	return vm.setMemberResult(targetRef, vm.mem.ReadString(keyRef), v) // array-aware
}

// ── trap dispatchers ────────────────────────────────────────────────────────────────

// proxyGet is 10.5.8 [[Get]]. Handler and target are read at steps 1 and 4, BEFORE the trap runs, and
// the step-8 invariant check uses that captured target, so a trap that revokes its own proxy does not
// make [[Get]] itself throw (built-ins/Object/prototype/toString/proxy-revoked-during-get-call.js).
// A mid-flight revocation is observable at the caller's next step, e.g. GetFunctionRealm 10.2.5
// step 3.a, which dereferences [[ProxyHandler]].
func (vm *VM) proxyGet(targetRef, handlerRef, keyRef uint32, receiver value.Value) (value.Value, error) {
	if vm.isPrivateSymRef(keyRef) {
		return value.Undefined, nil
	}
	if e := vm.interceptorOf(handlerRef); e != nil {
		return vm.icGet(e, targetRef, keyRef, receiver)
	}
	trap, err := vm.getTrap(handlerRef, "get")
	if err != nil {
		return value.Undefined, err
	}
	if trap == value.Undefined {
		return vm.targetGet(targetRef, keyRef, receiver)
	}
	res, err := vm.call3(trap, vm.refValue(handlerRef), vm.refValue(targetRef), vm.keyValue(keyRef), receiver)
	if err != nil {
		return value.Undefined, err
	}
	// Invariant: a non-configurable non-writable data prop must report SameValue; a non-configurable
	// accessor with no getter must report undefined.
	if eCell, eOff, flags, found := vm.ownEntry(targetRef, keyRef); found && flags&value.PropConfigurable == 0 {
		cur, readOnly, err := vm.readOnlyData(targetRef, eCell, eOff, flags)
		if err != nil {
			return value.Undefined, err
		}
		switch {
		case readOnly && !vm.sameValue(res, cur):
			return value.Undefined, vm.throwType("'get' on proxy: property '" + vm.keyName(keyRef) + "' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value (expected '" +
				vm.NoSideEffectsToString(cur) + "' but got '" + vm.NoSideEffectsToString(res) + "')")
		case !readOnly && flags&value.PropAccessor != 0 && !vm.accessorGetter(vm.entryPayload(eCell, eOff)).IsFunction() && res != value.Undefined:
			return value.Undefined, vm.throwType("'get' on proxy: property '" + vm.keyName(keyRef) + "' is a non-configurable accessor property on the proxy target and does not have a getter function")
		}
	}
	return res, nil
}

func (vm *VM) proxySet(targetRef, handlerRef, keyRef uint32, v, receiver value.Value) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return false, nil
	}
	if e := vm.interceptorOf(handlerRef); e != nil {
		return vm.icSet(e, targetRef, keyRef, v, receiver)
	}
	trap, err := vm.getTrap(handlerRef, "set")
	if err != nil {
		return false, err
	}
	if trap == value.Undefined {
		// 7. If trap is undefined, return ? target.[[Set]](P, V, Receiver) — the ORIGINAL receiver
		// (the proxy, or an object inheriting from it), so an accessor setter's `this` and any data
		// write land on the receiver, not the target. targetSet would wrongly use the target.
		return vm.setWithReceiver(vm.refValue(targetRef), keyRef, v, receiver)
	}
	res, err := vm.Call(trap, vm.refValue(handlerRef), []value.Value{vm.refValue(targetRef), vm.keyValue(keyRef), v, receiver})
	if err != nil {
		return false, err
	}
	if !vm.toBoolean(res) {
		return false, nil
	}
	// Invariant: a truish trap can't disagree with a non-configurable non-writable data prop, nor
	// claim success on a non-configurable accessor that has no setter.
	if eCell, eOff, flags, found := vm.ownEntry(targetRef, keyRef); found && flags&value.PropConfigurable == 0 {
		cur, readOnly, err := vm.readOnlyData(targetRef, eCell, eOff, flags)
		if err != nil {
			return false, err
		}
		switch {
		case readOnly && !vm.sameValue(v, cur):
			return false, vm.throwType("'set' on proxy: trap returned truish for property '" + vm.keyName(keyRef) + "' which exists in the proxy target as a non-configurable and non-writable data property with a different value")
		case !readOnly && flags&value.PropAccessor != 0 && !vm.accessorSetter(vm.entryPayload(eCell, eOff)).IsFunction():
			return false, vm.throwType("'set' on proxy: trap returned truish for property '" + vm.keyName(keyRef) + "' which exists in the proxy target as a non-configurable accessor property without a setter")
		}
	}
	return true, nil
}

// readOnlyData is the value of holder's own entry at (eCell, eOff) when the entry reads as a
// non-writable data property, a legacy caller or arguments included (legacyEntry).
func (vm *VM) readOnlyData(holder, eCell uint32, eOff int, flags uint32) (value.Value, bool, error) {
	switch {
	case vm.legacyEntry(eCell, eOff, flags):
		v, err := vm.legacyValue(holder, eCell, eOff)
		return v, true, err
	case flags&(value.PropAccessor|value.PropWritable) == 0:
		return vm.entryValue(eCell, eOff), true, nil
	}
	return value.Undefined, false, nil
}

func (vm *VM) proxyHas(targetRef, handlerRef, keyRef uint32) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return false, nil
	}
	if e := vm.interceptorOf(handlerRef); e != nil {
		return vm.icHas(e, targetRef, keyRef)
	}
	trap, err := vm.getTrap(handlerRef, "has")
	if err != nil {
		return false, err
	}
	if trap == value.Undefined {
		return vm.hasPropertyRef(targetRef, keyRef, vm.keyNameForArray(keyRef))
	}
	res, err := vm.call2(trap, vm.refValue(handlerRef), vm.refValue(targetRef), vm.keyValue(keyRef))
	if err != nil {
		return false, err
	}
	if vm.toBoolean(res) {
		return true, nil
	}
	// Invariant: a falsish trap can't hide a non-configurable own key, nor an own key of a
	// non-extensible target.
	if _, _, flags, found := vm.ownEntry(targetRef, keyRef); found {
		if flags&value.PropConfigurable == 0 {
			return false, vm.throwType("'has' on proxy: trap returned falsish for property '" + vm.keyName(keyRef) + "' which exists in the proxy target as non-configurable")
		}
		if !vm.isExtensible(targetRef) {
			return false, vm.throwType("'has' on proxy: trap returned falsish for property '" + vm.keyName(keyRef) + "' but the proxy target is not extensible")
		}
	}
	return false, nil
}

func (vm *VM) proxyDelete(targetRef, handlerRef, keyRef uint32) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return true, nil
	}
	if e := vm.interceptorOf(handlerRef); e != nil {
		return vm.icDelete(e, targetRef, keyRef)
	}
	trap, err := vm.getTrap(handlerRef, "deleteProperty")
	if err != nil {
		return false, err
	}
	if trap == value.Undefined {
		return vm.targetDeleteResult(targetRef, keyRef) // target.[[Delete]] (proxy-aware)
	}
	res, err := vm.call2(trap, vm.refValue(handlerRef), vm.refValue(targetRef), vm.keyValue(keyRef))
	if err != nil {
		return false, err
	}
	if !vm.toBoolean(res) {
		return false, nil
	}
	// Invariants (steps 10-14): targetDesc = target.[[GetOwnProperty]](P); undefined → success. A
	// non-configurable own property can't be reported deleted, nor any own property of a non-extensible target.
	targetDesc, err := vm.ownDescriptorResult(targetRef, keyRef)
	if err != nil {
		return false, err
	}
	if targetDesc == value.Undefined {
		return true, nil
	}
	if _, cv := vm.descGet(targetDesc, "configurable"); !vm.toBoolean(cv) {
		return false, vm.throwType("'deleteProperty' on proxy: trap returned truish for property '" + vm.keyName(keyRef) + "' which is non-configurable in the proxy target")
	}
	ext, err := vm.isExtensibleResult(targetRef)
	if err != nil {
		return false, err
	}
	if !ext {
		return false, vm.throwType("'deleteProperty' on proxy: trap returned truish for property '" + vm.keyName(keyRef) + "' but the proxy target is non-extensible")
	}
	return true, nil
}

// ── trap dispatchers (ownKeys / getOwnPropertyDescriptor / defineProperty) ───────────

// ownKeyList is the ordinary [[OwnPropertyKeys]]: integer-index keys in ascending numeric order
// (dense array slots AND any integer-named entries, e.g. a plain object's `{5: x}` or a sparse-array
// tail), then "length" (arrays only) and the remaining string keys in insertion order, then symbol
// keys in insertion order — each as a String/Symbol value.
func (vm *VM) ownKeyList(objRef uint32) ([]value.Value, error) {
	// A Module Namespace's [[OwnPropertyKeys]] IS its export list, so a deferred namespace has to
	// evaluate before it can name one (there is no key here to be symbol-like about).
	if err := vm.deferredTouch(objRef, 0); err != nil {
		return nil, err
	}
	vm.maybeMaterializeFuncTail(objRef) // [[OwnPropertyKeys]] reports the non-enumerable lazy tail
	type indexed struct {
		idx uint32
		v   value.Value
	}
	var ints []indexed
	var syms []value.Value
	// Sized for the entries up front: the per-entry appends below no longer regrow it.
	strKeys := make([]value.Value, 0, vm.readU32(objRef, value.ObjCountOff))
	isArray := false
	if elems := vm.arrayElements(objRef); elems != 0 {
		isArray = true
		// Only PRESENT dense slots are own index properties — a hole is not (and an evicted accessor's
		// index comes from the named-entry scan below, so skipping holes here also avoids a duplicate).
		end := min(vm.readU32(elems, value.ElemCapOff), vm.readU32(elems, value.ElemLengthOff))
		for i := uint32(0); i < end; i++ {
			if err := vm.poll(); err != nil {
				return nil, err
			}
			if vm.rawSlot(elems, i).IsMissing() {
				continue
			}
			s, err := vm.indexStringValue(i)
			if err != nil {
				return nil, err
			}
			ints = append(ints, indexed{i, s})
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 && !vm.taOutOfBounds(ta) { // integer-indexed exotic: indices 0..len-1
		for i := uint32(0); i < vm.taLength(ta); i++ {
			if err := vm.poll(); err != nil {
				return nil, err
			}
			s, err := vm.indexStringValue(i)
			if err != nil {
				return nil, err
			}
			ints = append(ints, indexed{i, s})
		}
	}
	isString := false
	if n, ok := vm.boxedStringUnitLen(objRef); ok { // String exotic: char indices + "length" are own keys
		isString = true
		for i := 0; i < n; i++ {
			if err := vm.poll(); err != nil {
				return nil, err
			}
			s, err := vm.indexStringValue(uint32(i))
			if err != nil {
				return nil, err
			}
			ints = append(ints, indexed{uint32(i), s})
		}
	}
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		if !isOwnProperty(vm.readU32(cellRef, eOff+value.PropFlagsOff)) {
			// A private element (a class `#x`, or one of the VM's own internal slots) is not an own
			// property key: leaking it would hand user code the unforgeable mangled name.
			return true
		}
		if vm.isSymbolKey(nameRef) {
			syms = append(syms, value.NewSymbol(nameRef))
			return true
		}
		// The entry's name is an interned, immutable String cell: it IS the key value (keyValue), with
		// no copy out of the arena and back. The index test reads it in place -- nothing allocates
		// between the view and its last use.
		s := value.NewString(nameRef)
		if idx, ok := canonicalIndexString(vm.mem.ViewString(nameRef)); ok {
			ints = append(ints, indexed{idx, s})
		} else {
			strKeys = append(strKeys, s)
		}
		return true
	})
	if len(ints) == 0 && len(syms) == 0 && !isArray && !isString {
		return strKeys, nil // insertion order is the whole answer: no second copy
	}
	sort.SliceStable(ints, func(a, b int) bool { return ints[a].idx < ints[b].idx })
	out := make([]value.Value, 0, len(ints)+len(strKeys)+len(syms)+1)
	for _, e := range ints {
		out = append(out, e.v)
	}
	if isArray || isString { // "length" follows all integer indices, ahead of other string keys
		l, err := vm.AllocString("length")
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	out = append(out, strKeys...)
	return append(out, syms...), nil
}

// targetOwnFlags returns the attribute flags of an own property of objRef (array-aware), and whether
// it exists — the ordinary [[GetOwnProperty]] used by the proxy invariants.
func (vm *VM) targetOwnFlags(objRef, keyRef uint32) (flags uint32, found bool) {
	if elems := vm.arrayElements(objRef); elems != 0 && !vm.isSymbolKey(keyRef) {
		name := vm.mem.ReadString(keyRef)
		if name == "length" {
			return value.PropWritable, true
		}
		// Bound by BOTH length and cap, and answer only for a real dense element: `length > cap` is
		// legal, and an unconditional answer would skip the ownEntry lookup below, where a sparse
		// index's real attributes live. The answer feeds the Proxy ownKeys invariant.
		if idx, ok := canonicalIndexString(name); ok {
			cap := vm.readU32(elems, value.ElemCapOff)
			if l := vm.readU32(elems, value.ElemLengthOff); l < cap {
				cap = l
			}
			if idx < cap && !vm.rawSlot(elems, idx).IsMissing() {
				return vm.elemFlags(elems, idx), true
			}
		}
	}
	_, _, flags, found = vm.ownEntry(objRef, keyRef)
	return
}

// targetOwnDescriptor is the ordinary [[GetOwnProperty]] returning a fresh descriptor object (or
// undefined) — the single source of truth, shared by hostGetOwnPropertyDescriptor and the proxy
// trap-missing forwarding (so an exotic array/String target seen through a proxy reports the same
// descriptor as a direct lookup). It covers array index/length and String-exotic index/length owns.
func (vm *VM) targetOwnDescriptor(objRef, keyRef uint32) (value.Value, error) {
	// A Module Namespace's [[GetOwnProperty]] step 4 IS `? O.[[Get]](P, O)`, so an export whose binding
	// is still in its TDZ throws here rather than reporting a descriptor. Placed in the ordinary
	// [[GetOwnProperty]] itself so every route reaches it — Object.getOwnPropertyDescriptor calls this
	// directly, not through ownDescriptorResult.
	if err := vm.nsOwnPropertyGuard(objRef, keyRef); err != nil {
		return value.Undefined, err
	}
	name := vm.keyIndexName(keyRef)
	if elems := vm.arrayElements(objRef); elems != 0 && name != "" {
		if name == "length" { // length: (non-)writable per the flag, non-enumerable, non-configurable
			lenFlags := uint32(0)
			if vm.arrayLengthWritable(elems) {
				lenFlags = value.PropWritable
			}
			return vm.makeDescriptor(value.Number(float64(vm.readU32(elems, value.ElemLengthOff))), lenFlags)
		}
		if idx, ok := canonicalIndexString(name); ok {
			length := vm.readU32(elems, value.ElemLengthOff)
			if idx < vm.readU32(elems, value.ElemCapOff) && idx < length {
				if !vm.rawSlot(elems, idx).IsMissing() {
					return vm.makeDescriptor(vm.elemAt(elems, idx), vm.elemFlags(elems, idx))
				}
				// a hole within cap → an evicted accessor lives as a named entry; fall through to it below
			} else if idx >= length {
				return value.Undefined, nil // past length: no such index property
			}
			// idx in [cap, length) (sparse tail) or a hole: resolve via the named-entry scan below
		}
	} else if dict := vm.arrayDict(objRef); dict != 0 && name != "" { // sparse (dictionary) array
		if name == "length" {
			lenFlags := uint32(0)
			if vm.arrayLengthWritable(dict) {
				lenFlags = value.PropWritable
			}
			return vm.makeDescriptor(value.Number(float64(vm.readU32(dict, value.ADLengthOff))), lenFlags)
		}
		if idx, ok := canonicalIndexString(name); ok {
			if v, flags, found := vm.dictGet(dict, idx); found {
				return vm.makeDescriptor(v, flags)
			}
			// not in the dict — may be an accessor evicted to a named entry; else absent (named scan below)
		}
	}
	if ta := vm.typedArrayParts(objRef); ta != 0 && name != "" { // Integer-Indexed exotic [[GetOwnProperty]]
		if numIdx, ok := canonicalNumericIndex(name); ok {
			if !vm.validIntegerIndex(ta, numIdx) {
				return value.Undefined, nil // out-of-bounds / detached / non-integer canonical numeric → no property
			}
			v, err := vm.typedArrayGet(ta, uint32(numIdx))
			if err != nil {
				return value.Undefined, err
			}
			// data descriptor {writable:true, enumerable:true, configurable:true} (the index is configurable per current spec)
			return vm.makeDescriptor(v, value.PropWritable|value.PropEnumerable|value.PropConfigurable)
		}
	}
	if n, ok := vm.boxedStringUnitLen(objRef); ok && name != "" { // String exotic own properties
		if name == "length" { // non-writable, non-enumerable, non-configurable
			return vm.makeDescriptor(value.Number(float64(n)), 0)
		}
		if idx, ok := canonicalIndexString(name); ok && int(idx) < n {
			ch, _ := vm.exoticOwnValue(objRef, keyRef) // the indexed char: enumerable, non-writable, non-configurable
			return vm.makeDescriptor(ch, value.PropEnumerable)
		}
		// an out-of-range canonical index may still be an own named property (e.g. str[20]=20) → fall through
	}
	eCell, eOff, flags, found := vm.ownEntry(objRef, keyRef)
	if !found {
		return value.Undefined, nil
	}
	if vm.legacyEntry(eCell, eOff, flags) {
		v, err := vm.legacyValue(objRef, eCell, eOff)
		if err != nil {
			return value.Undefined, err
		}
		return vm.makeDescriptor(v, 0)
	}
	if flags&value.PropAccessor != 0 {
		acc := vm.entryPayload(eCell, eOff)
		if g := vm.accessorGetter(acc); vm.isLazyDataGetter(g) { // read it, then report the data property
			v, err := vm.Call(g, vm.refValue(objRef), nil)
			if err != nil {
				return value.Undefined, err
			}
			if _, _, now, found := vm.ownEntry(objRef, keyRef); found && now&value.PropAccessor != 0 { // native
				return vm.makeDescriptor(v, vm.dataAccessorFlags(acc, flags))
			}
			return vm.targetOwnDescriptor(objRef, keyRef)
		}
		return vm.makeAccessorDescriptor(vm.accessorGetter(acc), vm.accessorSetter(acc), flags)
	}
	return vm.makeDescriptor(vm.entryValue(eCell, eOff), flags)
}

// ownDescriptorResult / deleteResult / preventExtensionsResult are the proxy-aware [[GetOwnProperty]] /
// [[Delete]] / [[PreventExtensions]]: a proxy target dispatches to its own trap chain (so a trap-absent
// forward against a proxy target recurses and propagates throws), an ordinary target to the ordinary op.
func (vm *VM) ownDescriptorResult(objRef, keyRef uint32) (value.Value, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxyGetOwnProperty(t, h, keyRef)
	}
	return vm.targetOwnDescriptor(objRef, keyRef)
}

func (vm *VM) targetDeleteResult(objRef, keyRef uint32) (bool, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxyDelete(t, h, keyRef)
	}
	if err := vm.deferredTouch(objRef, keyRef); err != nil { // [[Delete]] consults GetModuleExportsList
		return false, err
	}
	return vm.deleteProp(objRef, keyRef), nil
}

func (vm *VM) preventExtensionsResult(objRef uint32) (bool, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxyPreventExtensions(t, h)
	}
	vm.preventExtensions(objRef)
	return true, nil
}

// isCompatibleDescriptor is IsCompatiblePropertyDescriptor — ValidateAndApplyPropertyDescriptor with no
// target object (validation only): may `desc` be applied over the current own descriptor `current`
// (Undefined = key absent) of an `extensible`-or-not target? `desc` is a (possibly partial) descriptor
// object, `current` a complete one. Used by the proxy defineProperty / getOwnPropertyDescriptor invariants.
func (vm *VM) isCompatibleDescriptor(extensible bool, desc, current value.Value) bool {
	if current == value.Undefined {
		return extensible
	}
	hasC, cv := vm.descGet(desc, "configurable")
	hasE, ev := vm.descGet(desc, "enumerable")
	hasV, vv := vm.descGet(desc, "value")
	hasW, wv := vm.descGet(desc, "writable")
	hasG, gv := vm.descGet(desc, "get")
	hasS, sv := vm.descGet(desc, "set")
	if !hasC && !hasE && !hasV && !hasW && !hasG && !hasS {
		return true // every field absent
	}
	if _, curC := vm.descGet(current, "configurable"); vm.toBoolean(curC) {
		return true // a configurable current property accepts any change
	}
	if hasC && vm.toBoolean(cv) {
		return false // can't make a non-configurable property configurable
	}
	if _, curE := vm.descGet(current, "enumerable"); hasE && vm.toBoolean(ev) != vm.toBoolean(curE) {
		return false
	}
	descAccessor, descData := hasG || hasS, hasV || hasW
	hcg, _ := vm.descGet(current, "get")
	hcs, _ := vm.descGet(current, "set")
	curAccessor := hcg || hcs
	if (descAccessor || descData) && descAccessor != curAccessor {
		return false // can't toggle accessor↔data on a non-configurable property
	}
	if curAccessor {
		if _, curG := vm.descGet(current, "get"); hasG && !vm.sameValue(gv, curG) {
			return false
		}
		if _, curS := vm.descGet(current, "set"); hasS && !vm.sameValue(sv, curS) {
			return false
		}
		return true
	}
	if _, curW := vm.descGet(current, "writable"); !vm.toBoolean(curW) { // current non-writable data
		if hasW && vm.toBoolean(wv) {
			return false
		}
		if _, curV := vm.descGet(current, "value"); hasV && !vm.sameValue(vv, curV) {
			return false
		}
	}
	return true
}

// keyID is a property key's identity: a symbol's ref, or a string's interned key, which its text
// alone decides.
func (vm *VM) keyID(v value.Value) (uint32, error) {
	if v.IsSymbol() {
		return v.Ref(), nil
	}
	return vm.heap.InternPropKeyRef(v.Ref())
}

func (vm *VM) proxyOwnKeys(targetRef, handlerRef uint32) ([]value.Value, error) {
	if e := vm.interceptorOf(handlerRef); e != nil {
		return vm.icOwnKeys(e, targetRef)
	}
	trap, err := vm.getTrap(handlerRef, "ownKeys")
	if err != nil {
		return nil, err
	}
	if trap == value.Undefined {
		return vm.allOwnKeys(targetRef) // target.[[OwnPropertyKeys]]: recurses if the target is itself a proxy
	}
	res, err := vm.call1(trap, vm.refValue(handlerRef), vm.refValue(targetRef))
	if err != nil {
		return nil, err
	}
	if !res.IsObjectLike() {
		return nil, vm.throwType("'ownKeys' on proxy: trap result is not an object")
	}
	// CreateListFromArrayLike(trapResult, « String, Symbol »): the trap may return ANY array-like, read
	// through Get("length") then Get("0")...
	keys, err := vm.createListFromArrayLike(res)
	if err != nil {
		return nil, err
	}
	// The keys live in Go alone, and a proxy target's traps below run JS.
	defer vm.releaseRoots(vm.holdRoots(keys...))
	seen := make(map[uint32]bool, len(keys))
	for _, k := range keys {
		if !k.IsString() && !k.IsSymbol() {
			return nil, vm.throwType("'ownKeys' on proxy: trap result contains a non-string, non-symbol key")
		}
		id, err := vm.keyID(k)
		if err != nil {
			return nil, err
		}
		if seen[id] {
			return nil, vm.throwType("'ownKeys' on proxy: trap result contains duplicate entries")
		}
		seen[id] = true
	}
	// Invariants: every non-configurable own key of the target must appear; a non-extensible target's
	// trap result must be exactly the target's own keys.
	extensible := vm.isExtensible(targetRef)
	targetKeys, err := vm.allOwnKeys(targetRef)
	if err != nil {
		return nil, err
	}
	targetSet := make(map[uint32]bool, len(targetKeys))
	for _, tk := range targetKeys {
		kr, err := vm.keyID(tk)
		if err != nil {
			return nil, err
		}
		targetSet[kr] = true
		flags, found := vm.targetOwnFlags(targetRef, kr)
		if found && flags&value.PropConfigurable == 0 && !seen[kr] {
			return nil, vm.throwType("'ownKeys' on proxy: trap result did not include a non-configurable key of the target")
		}
		if !extensible && !seen[kr] {
			return nil, vm.throwType("'ownKeys' on proxy: trap result did not include a key of the non-extensible target")
		}
	}
	if !extensible {
		for _, k := range keys {
			id, err := vm.keyID(k)
			if err != nil {
				return nil, err
			}
			if !targetSet[id] {
				return nil, vm.throwType("'ownKeys' on proxy: trap result contains a key not present on the non-extensible target")
			}
		}
	}
	return keys, nil
}

// normalizeDescriptor turns a (possibly partial) descriptor object into a complete, fresh descriptor
// — FromPropertyDescriptor(ToPropertyDescriptor(d)).
func (vm *VM) normalizeDescriptor(d value.Value) (value.Value, error) {
	hasGet, getV := vm.descGet(d, "get")
	hasSet, setV := vm.descGet(d, "set")
	_, wv := vm.descGet(d, "writable")
	_, ev := vm.descGet(d, "enumerable")
	_, cv := vm.descGet(d, "configurable")
	flags := uint32(0)
	if vm.toBoolean(ev) {
		flags |= value.PropEnumerable
	}
	if vm.toBoolean(cv) {
		flags |= value.PropConfigurable
	}
	if hasGet || hasSet {
		g, s := value.Undefined, value.Undefined
		if hasGet {
			g = getV
		}
		if hasSet {
			s = setV
		}
		return vm.makeAccessorDescriptor(g, s, flags)
	}
	if vm.toBoolean(wv) {
		flags |= value.PropWritable
	}
	_, val := vm.descGet(d, "value")
	return vm.makeDescriptor(val, flags)
}

func (vm *VM) proxyGetOwnProperty(targetRef, handlerRef, keyRef uint32) (value.Value, error) {
	if vm.isPrivateSymRef(keyRef) {
		return value.Undefined, nil
	}
	if e := vm.interceptorOf(handlerRef); e != nil {
		return vm.icGetOwnProperty(e, targetRef, keyRef)
	}
	trap, err := vm.getTrap(handlerRef, "getOwnPropertyDescriptor")
	if err != nil {
		return value.Undefined, err
	}
	if trap == value.Undefined {
		if t, h, ok := vm.proxyParts(targetRef); ok { // target.[[GetOwnProperty]]: recurse on a proxy target
			return vm.proxyGetOwnProperty(t, h, keyRef)
		}
		return vm.targetOwnDescriptor(targetRef, keyRef)
	}
	res, err := vm.call2(trap, vm.refValue(handlerRef), vm.refValue(targetRef), vm.keyValue(keyRef))
	if err != nil {
		return value.Undefined, err
	}
	if res != value.Undefined && !res.IsObjectLike() {
		return value.Undefined, vm.throwType("'getOwnPropertyDescriptor' on proxy: trap result is neither an object nor undefined")
	}
	// The result and the target's descriptor live in Go alone while a proxy target's traps run.
	defer vm.releaseRoots(vm.holdRoots(res))
	targetDesc, err := vm.ownDescriptorResult(targetRef, keyRef) // target.[[GetOwnProperty]] (proxy-aware)
	if err != nil {
		return value.Undefined, err
	}
	vm.holdRoots(targetDesc)
	targetFound := targetDesc != value.Undefined
	extensible, err := vm.isExtensibleResult(targetRef)
	if err != nil {
		return value.Undefined, err
	}
	targetConfigurable := false
	if targetFound {
		_, tcv := vm.descGet(targetDesc, "configurable")
		targetConfigurable = vm.toBoolean(tcv)
	}
	if res == value.Undefined {
		if targetFound && !targetConfigurable {
			return value.Undefined, vm.throwType("'getOwnPropertyDescriptor' on proxy: trap returned undefined for a non-configurable property")
		}
		if targetFound && !extensible {
			return value.Undefined, vm.throwType("'getOwnPropertyDescriptor' on proxy: trap returned undefined for a property of a non-extensible target")
		}
		return value.Undefined, nil
	}
	desc, err := vm.normalizeDescriptor(res) // CompletePropertyDescriptor: a complete result descriptor
	if err != nil {
		return value.Undefined, err
	}
	// Step 18-19: the completed result must be compatible with the target's own descriptor.
	if !vm.isCompatibleDescriptor(extensible, desc, targetDesc) {
		return value.Undefined, vm.throwType("'getOwnPropertyDescriptor' on proxy: trap reported a descriptor for property '" + vm.keyName(keyRef) + "' that is incompatible with the existing property in the proxy target")
	}
	_, cv := vm.descGet(res, "configurable")
	if vm.toBoolean(cv) { // a configurable result descriptor: no further invariant
		return desc, nil
	}
	// Step 20: a non-configurable result descriptor requires a non-configurable target property...
	if !targetFound || targetConfigurable {
		return value.Undefined, vm.throwType("'getOwnPropertyDescriptor' on proxy: trap reported a non-configurable descriptor for a configurable (or non-existent) property")
	}
	// ...and (step 20b) a non-writable result may not claim a writable target data property.
	if hasW, wv := vm.descGet(desc, "writable"); hasW && !vm.toBoolean(wv) {
		if _, tw := vm.descGet(targetDesc, "writable"); vm.toBoolean(tw) {
			return value.Undefined, vm.throwType("'getOwnPropertyDescriptor' on proxy: trap reported a non-configurable, non-writable descriptor for property '" + vm.keyName(keyRef) + "' which is writable in the proxy target")
		}
	}
	return desc, nil
}

func (vm *VM) proxyDefineOwnProperty(targetRef, handlerRef, keyRef uint32, descObj value.Value) (bool, error) {
	return vm.proxyDefineOwnPropertyWith(targetRef, handlerRef, keyRef, descObj, nil)
}

// proxyDefineOwnPropertyWith is the Proxy [[DefineOwnProperty]] when the caller may hold the
// descriptor as a RECORD (rec != nil) -- which, per spec, is always what this method receives.
//
// With no defineProperty trap the spec forwards the RECORD to the target (step 6:
// `target.[[DefineOwnProperty]](P, Desc)`) and never reads anything back out of an object. Re-parsing
// a descriptor object materialized from a record would walk HasProperty("get"/"set") to
// Object.prototype, so a caller with a record passes it, and the object is built only if a trap
// exists to receive it. getTrap still runs exactly once: a getter on the handler's "defineProperty"
// is observable.
func (vm *VM) proxyDefineOwnPropertyWith(targetRef, handlerRef, keyRef uint32, descObj value.Value, rec *descFields) (bool, error) {
	if vm.isPrivateSymRef(keyRef) {
		return false, nil
	}
	if e := vm.interceptorOf(handlerRef); e != nil {
		return vm.icDefineOwnProperty(e, targetRef, keyRef, descObj, rec)
	}
	trap, err := vm.getTrap(handlerRef, "defineProperty")
	if err != nil {
		return false, err
	}
	if trap == value.Undefined {
		if rec != nil {
			return vm.defineFromFields(targetRef, keyRef, vm.keyNameForArray(keyRef), *rec)
		}
		return vm.defineFromDesc(targetRef, keyRef, vm.keyNameForArray(keyRef), descObj)
	}
	if rec != nil && descObj == value.Undefined {
		if descObj, err = vm.fromDescFields(*rec); err != nil {
			return false, err
		}
	}
	// descObj, which may have just been made from rec, and the target's descriptor live in Go alone
	// while the trap and a proxy target's traps run.
	defer vm.releaseRoots(vm.holdRoots(descObj))
	res, err := vm.call3(trap, vm.refValue(handlerRef), vm.refValue(targetRef), vm.keyValue(keyRef), descObj)
	if err != nil {
		return false, err
	}
	if !vm.toBoolean(res) {
		return false, nil
	}
	targetDesc, err := vm.ownDescriptorResult(targetRef, keyRef)
	if err != nil {
		return false, err
	}
	vm.holdRoots(targetDesc)
	extensible, err := vm.isExtensibleResult(targetRef)
	if err != nil {
		return false, err
	}
	hasConfig, cv := vm.descGet(descObj, "configurable")
	settingConfigFalse := hasConfig && !vm.toBoolean(cv)
	if targetDesc == value.Undefined {
		if !extensible {
			return false, vm.throwType("'defineProperty' on proxy: trap returned truish for adding a property to a non-extensible target")
		}
		if settingConfigFalse {
			return false, vm.throwType("'defineProperty' on proxy: trap returned truish for defining a non-configurable property which is non-existent on the target")
		}
		return true, nil
	}
	// targetDesc is not undefined: Desc must be compatible with it (step 21a), can't make a configurable
	// target property non-configurable (21b), and can't make a non-configurable writable data property
	// non-writable (21c).
	if !vm.isCompatibleDescriptor(extensible, descObj, targetDesc) {
		return false, vm.throwType("'defineProperty' on proxy: trap returned truish for adding property '" + vm.keyName(keyRef) + "' that is incompatible with the existing property in the proxy target")
	}
	_, tc := vm.descGet(targetDesc, "configurable")
	if settingConfigFalse && vm.toBoolean(tc) {
		return false, vm.throwType("'defineProperty' on proxy: trap returned truish for defining a non-configurable property on a configurable target property")
	}
	// A non-configurable, writable data target property (has a [[Writable]] field, which is true): Desc
	// may not flip it non-writable.
	if hasTW, twv := vm.descGet(targetDesc, "writable"); hasTW && !vm.toBoolean(tc) && vm.toBoolean(twv) {
		if hasW, wv := vm.descGet(descObj, "writable"); hasW && !vm.toBoolean(wv) {
			return false, vm.throwType("'defineProperty' on proxy: trap returned truish for defining a non-writable property on a non-configurable writable target property")
		}
	}
	return true, nil
}

// proxyEnumerableStringKeys is EnumerableOwnPropertyNames for a proxy (Object.keys / for-in / JSON):
// the own string keys whose [[GetOwnProperty]] descriptor exists and is enumerable, in trap order.
// Each step reads the proxy's handler afresh, as a trap may have revoked it.
func (vm *VM) proxyEnumerableStringKeys(proxyRef uint32) ([]value.Value, error) {
	t, h, _ := vm.proxyParts(proxyRef)
	keys, err := vm.proxyOwnKeys(t, h)
	if err != nil {
		return nil, err
	}
	// The keys live in Go alone while each getOwnPropertyDescriptor trap runs.
	defer vm.releaseRoots(vm.holdRoots(keys...))
	var out []value.Value
	for _, k := range keys {
		if !k.IsString() {
			continue
		}
		kr, err := vm.propKeyOf(k)
		if err != nil {
			return nil, err
		}
		desc, err := vm.ownDescriptorResult(proxyRef, kr)
		if err != nil {
			return nil, err
		}
		if desc == value.Undefined {
			continue
		}
		if _, ev := vm.descGet(desc, "enumerable"); vm.toBoolean(ev) {
			out = append(out, k)
		}
	}
	return out, nil
}

// ── trap dispatchers (getPrototypeOf / setPrototypeOf / isExtensible / preventExtensions) ──

// targetProto reads objRef's [[Prototype]] as a Value (a callable proto stays callable; 0 == null).
func (vm *VM) targetProto(objRef uint32) value.Value {
	if p := vm.readU32(objRef, value.ObjProtoOff); p != 0 {
		return vm.refValue(p)
	}
	return value.Null
}

// setProtoResult / getProtoResult / isExtensibleResult are the proxy-aware [[SetPrototypeOf]] /
// [[GetPrototypeOf]] / [[IsExtensible]]: a proxy target dispatches to its own trap chain (so a
// trap-absent forward, or an invariant check, against a proxy target recurses and propagates throws);
// an ordinary target uses the ordinary operation.
func (vm *VM) setProtoResult(objRef uint32, proto value.Value) (bool, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxySetProto(t, h, proto)
	}
	return vm.ordinarySetProto(objRef, proto)
}

func (vm *VM) getProtoResult(objRef uint32) (value.Value, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxyGetProto(t, h)
	}
	return vm.targetProto(objRef), nil
}

func (vm *VM) isExtensibleResult(objRef uint32) (bool, error) {
	if t, h, ok := vm.proxyParts(objRef); ok {
		return vm.proxyIsExtensible(t, h)
	}
	return vm.isExtensible(objRef), nil
}

// ordinarySetProto is the ordinary [[SetPrototypeOf]] (10.1.2.1): SameValue with the current prototype
// is a no-op success (even for an immutable / non-extensible object); otherwise the immutable
// %Object.prototype%, a non-extensible object, or a change that would create a prototype cycle all
// reject (return false — the caller maps that to a TypeError where the spec does). A non-object/non-null
// proto throws (callers validate first; only Object.setPrototypeOf reaches this).
func (vm *VM) ordinarySetProto(objRef uint32, proto value.Value) (bool, error) {
	vm.bumpForOfEpoch() // a re-parented receiver or iterator prototype (see bumpForOfEpoch)
	var newProto uint32
	switch {
	case proto.IsObjectLike():
		newProto = proto.Ref()
	case proto == value.Null:
		newProto = 0
	default:
		return false, vm.protoNotObject(proto)
	}
	if newProto == vm.readU32(objRef, value.ObjProtoOff) {
		return true, nil // SameValue → no-op success
	}
	if objRef == vm.objectProto { // immutable prototype exotic (%Object.prototype%)
		return false, nil
	}
	if !vm.isExtensible(objRef) {
		return false, nil
	}
	// Cycle detection: reject if objRef is reachable from the proposed chain (ordinary prototypes only —
	// stop at a proxy link, whose [[GetPrototypeOf]] is non-ordinary).
	for p := newProto; p != 0; {
		if p == objRef {
			return false, nil
		}
		if _, _, isProxy := vm.proxyParts(p); isProxy {
			break
		}
		p = vm.readU32(p, value.ObjProtoOff)
	}
	if f := vm.readU32(objRef, value.ObjFlagsOff); f&value.ObjTAKindProto != 0 {
		// A kind prototype's [[Prototype]] is where a typed array's `length` lookup continues: the
		// lowered read's proof that it ends at the intrinsic getter no longer holds.
		vm.writeU32(objRef, value.ObjFlagsOff, f|value.ObjTALengthShadowed)
		vm.shapeDemote(objRef)
	} else if vm.joinsTAChain(objRef, newProto) {
		// An ordinary object reparented onto a typed array's chain (a subclass's prototype,
		// Buffer.prototype) joins the getter protector as a kind prototype: the native reads pass it
		// while it stays unshadowed.
		vm.writeU32(objRef, value.ObjFlagsOff, f|value.ObjTAKindProto)
		vm.shapeDemote(objRef)
	}
	if vm.iterReturnWatched(objRef) {
		// The new chain can reach a `return` no for-of fast path's entry guard ever saw, and a fast
		// path already running would then skip its close — in whichever realm these prototypes belong
		// to. Latch it like a defined `return`.
		vm.markIterReturnDefined()
	}
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjWatched != 0 && vm.forOfIterSelfWatched(objRef) {
		vm.markIterSelfPatched() // the new chain may hold another @@iterator
	}
	if err := vm.keepCtorName(objRef); err != nil {
		return false, err
	}
	vm.noteProtoChange(objRef)
	vm.writeU32(objRef, value.ObjProtoOff, newProto)
	vm.shapeDemote(objRef)
	return true, nil
}

func (vm *VM) proxyGetProto(targetRef, handlerRef uint32) (value.Value, error) {
	trap, err := vm.getTrap(handlerRef, "getPrototypeOf")
	if err != nil {
		return value.Undefined, err
	}
	if trap == value.Undefined {
		return vm.getProtoResult(targetRef) // target.[[GetPrototypeOf]] (proxy-aware)
	}
	res, err := vm.call1(trap, vm.refValue(handlerRef), vm.refValue(targetRef))
	if err != nil {
		return value.Undefined, err
	}
	if res != value.Null && !res.IsObjectLike() {
		return value.Undefined, vm.throwType("'getPrototypeOf' on proxy: trap returned neither object nor null")
	}
	defer vm.releaseRoots(vm.holdRoots(res)) // in Go alone while a proxy target's traps run
	ext, err := vm.isExtensibleResult(targetRef)
	if err != nil {
		return value.Undefined, err
	}
	if !ext {
		tp, err := vm.getProtoResult(targetRef)
		if err != nil {
			return value.Undefined, err
		}
		if !vm.sameValue(res, tp) {
			return value.Undefined, vm.throwType("'getPrototypeOf' on proxy: proxy target is non-extensible but the trap did not return its actual prototype")
		}
	}
	return res, nil
}

func (vm *VM) proxySetProto(targetRef, handlerRef uint32, proto value.Value) (bool, error) {
	trap, err := vm.getTrap(handlerRef, "setPrototypeOf")
	if err != nil {
		return false, err
	}
	if trap == value.Undefined {
		return vm.setProtoResult(targetRef, proto) // forward to the target's [[SetPrototypeOf]] (proxy-aware)
	}
	res, err := vm.call2(trap, vm.refValue(handlerRef), vm.refValue(targetRef), proto)
	if err != nil {
		return false, err
	}
	if !vm.toBoolean(res) {
		return false, nil
	}
	// Invariant only when the target is non-extensible: the trap's prototype must equal the target's.
	// [[IsExtensible]] / [[GetPrototypeOf]] on a proxy target may run a trap that throws — propagate it.
	ext, err := vm.isExtensibleResult(targetRef)
	if err != nil {
		return false, err
	}
	if !ext {
		tp, err := vm.getProtoResult(targetRef)
		if err != nil {
			return false, err
		}
		if !vm.sameValue(proto, tp) {
			return false, vm.throwType("'setPrototypeOf' on proxy: proxy target is non-extensible but the trap set a different prototype")
		}
	}
	return true, nil
}

func (vm *VM) proxyIsExtensible(targetRef, handlerRef uint32) (bool, error) {
	trap, err := vm.getTrap(handlerRef, "isExtensible")
	if err != nil {
		return false, err
	}
	if trap == value.Undefined {
		return vm.isExtensibleResult(targetRef) // target.[[IsExtensible]] (proxy-aware)
	}
	res, err := vm.call1(trap, vm.refValue(handlerRef), vm.refValue(targetRef))
	if err != nil {
		return false, err
	}
	b := vm.toBoolean(res)
	ext, err := vm.isExtensibleResult(targetRef)
	if err != nil {
		return false, err
	}
	if b != ext {
		return false, vm.throwType("'isExtensible' on proxy: trap result does not reflect extensibility of proxy target")
	}
	return b, nil
}

func (vm *VM) proxyPreventExtensions(targetRef, handlerRef uint32) (bool, error) {
	if vm.interceptorOf(handlerRef) != nil { // V8: an object with interceptors stays extensible
		return false, nil
	}
	trap, err := vm.getTrap(handlerRef, "preventExtensions")
	if err != nil {
		return false, err
	}
	if trap == value.Undefined {
		return vm.preventExtensionsResult(targetRef) // target.[[PreventExtensions]] (proxy-aware)
	}
	res, err := vm.call1(trap, vm.refValue(handlerRef), vm.refValue(targetRef))
	if err != nil {
		return false, err
	}
	b := vm.toBoolean(res)
	if b {
		ext, err := vm.isExtensibleResult(targetRef)
		if err != nil {
			return false, err
		}
		if ext {
			return false, vm.throwType("'preventExtensions' on proxy: trap returned truish but the proxy target is extensible")
		}
	}
	return b, nil
}

// proxyOwnKeysFiltered returns a JS array of the proxy's own keys of one kind (symbols when
// wantSymbols, else strings) — Object.getOwnPropertyNames / getOwnPropertySymbols.
func (vm *VM) proxyOwnKeysFiltered(targetRef, handlerRef uint32, wantSymbols bool) (value.Value, error) {
	keys, err := vm.proxyOwnKeys(targetRef, handlerRef)
	if err != nil {
		return value.Undefined, err
	}
	var out []value.Value
	for _, k := range keys {
		if k.IsSymbol() == wantSymbols {
			out = append(out, k)
		}
	}
	return vm.valueArray(out)
}

// ── trap dispatchers (apply / construct — callable proxies) ───────────────────────────

// holdProxyParts holds a called proxy's target and handler (closeRoots) and returns the mark that
// releases them: the proxy may be held by Go alone (a trap, a super constructor), and the trap's
// lookup runs script that can collect. A revoked proxy has no handler, and getTrap throws for it.
func (vm *VM) holdProxyParts(targetRef, handlerRef uint32) int {
	if handlerRef == 0 {
		return vm.holdRoots()
	}
	return vm.holdRoots(vm.refValue(targetRef), vm.refValue(handlerRef))
}

func (vm *VM) proxyCall(targetRef, handlerRef uint32, thisArg value.Value, args []value.Value) (value.Value, error) {
	defer vm.releaseRoots(vm.holdProxyParts(targetRef, handlerRef))
	trap, err := vm.getTrap(handlerRef, "apply")
	if err != nil {
		return value.Undefined, err
	}
	if trap == value.Undefined {
		return vm.Call(vm.refValue(targetRef), thisArg, args)
	}
	argArr, err := vm.valueArray(args)
	if err != nil {
		return value.Undefined, err
	}
	return vm.call3(trap, vm.refValue(handlerRef), vm.refValue(targetRef), thisArg, argArr)
}

func (vm *VM) proxyConstruct(targetRef, handlerRef uint32, args []value.Value, newTarget value.Value) (value.Value, error) {
	defer vm.releaseRoots(vm.holdProxyParts(targetRef, handlerRef))
	trap, err := vm.getTrap(handlerRef, "construct")
	if err != nil {
		return value.Undefined, err
	}
	if trap == value.Undefined {
		return vm.construct(vm.refValue(targetRef), args, newTarget)
	}
	argArr, err := vm.valueArray(args)
	if err != nil {
		return value.Undefined, err
	}
	res, err := vm.call3(trap, vm.refValue(handlerRef), vm.refValue(targetRef), argArr, newTarget)
	if err != nil {
		return value.Undefined, err
	}
	if !res.IsObjectLike() {
		return value.Undefined, vm.throwType("'construct' on proxy: trap returned a non-object")
	}
	return res, nil
}

// ── install ─────────────────────────────────────────────────────────────────────────────────

// installProxy binds the global Proxy constructor (a host constructor with NO .prototype, per spec)
// and its Proxy.revocable static.
func (vm *VM) installProxy() error {
	ctor, err := vm.DefineHostFunc(hostProxyCtor)
	if err != nil {
		return err
	}
	// length before name — built-in functions have own-property order [length, name].
	if err := vm.setFuncLength(ctor.Ref(), 2); err != nil {
		return err
	}
	if err := vm.setFuncName(ctor.Ref(), "Proxy"); err != nil {
		return err
	}
	revocable, err := vm.DefineHostFunc(hostProxyRevocable)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(revocable.Ref(), "revocable"); err != nil {
		return err
	}
	if err := vm.setFuncLength(revocable.Ref(), 2); err != nil {
		return err
	}
	vm.markNonConstructor(revocable)
	if err := vm.setHidden(ctor, "revocable", revocable); err != nil {
		return err
	}
	return vm.DefineGlobal("Proxy", ctor)
}

// hostProxyCtor implements `new Proxy(target, handler)`. Proxy is not legacy-callable: a plain call
// `Proxy(...)` (NewTarget undefined) is a TypeError.
func hostProxyCtor(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	if !vm.hostNewTarget.IsFunction() {
		return value.Undefined, vm.throwType("Constructor Proxy requires 'new'")
	}
	return vm.newProxy(arg(args, 0), arg(args, 1))
}

// hostProxyRevocable implements Proxy.revocable(target, handler) → { proxy, revoke }. revoke is an
// anonymous length-0 built-in bound over the realm's shared hostProxyRevoke with the proxy as its bound
// argument — its [[RevocableProxy]], held where the collector traces it: once the program drops the
// proxy, revoke is the only thing that reaches it (boundhost.go).
func hostProxyRevocable(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	proxy, err := vm.newProxy(arg(args, 0), arg(args, 1))
	if err != nil {
		return value.Undefined, err
	}
	revoke, err := vm.newBoundHost(bhProxyRevoke, 0, proxy)
	if err != nil {
		return value.Undefined, err
	}
	result, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.SetProperty(result, "proxy", proxy); err != nil {
		return value.Undefined, err
	}
	if err := vm.SetProperty(result, "revoke", revoke); err != nil {
		return value.Undefined, err
	}
	return result, nil
}

// hostProxyRevoke is a revocation function (28.2.2.1.1): zero the proxy's handler ref so every later
// trap throws. Bound argument: the proxy. A second call re-zeroes it, which is the spec's no-op. (The
// spec also clears [[RevocableProxy]]; a bound argument cannot be cleared, so a revoked proxy stays
// alive for as long as its revoke function does — memory, not behavior.)
func hostProxyRevoke(vm *VM, _ value.Value, a []value.Value) (value.Value, error) {
	if p := arg(a, 0); p.IsObjectLike() {
		if cell := vm.objInternal(p.Ref()); cell != 0 {
			vm.writeU32(cell, value.ProxyHandlerOff, 0)
		}
	}
	return value.Undefined, nil
}
