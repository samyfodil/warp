package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Private symbols are V8's v8::Private: symbols whose properties are an object's own hidden
// elements. Reading, writing, defining, deleting or testing a property by one touches only the
// object's own element (an entry flagged PropPrivate holding its value in a box, or an accessor
// pair), never its prototype chain or a proxy's trap or target, and every reflection that lists keys
// (own keys, spread, Object.assign, JSON, structured clone) skips it, as it skips a class's private
// fields; an own-property query by the symbol (hasOwnProperty, getOwnPropertyDescriptor) does see
// it. The element has a property's attributes but is never enumerable. A [[Set]] lands on the
// receiver whatever its extensibility, and fails on a primitive or a proxy, which JS code cannot give
// one (strict code throws V8's "Cannot pass private property name to proxy trap"); a define on a
// proxy fails too. An embedder keeps internal state on objects this way (node's transfer modes,
// module records), on a proxy as well.

// proxyPrivateMessage is V8's kProxyPrivate.
const proxyPrivateMessage = "Cannot pass private property name to proxy trap"

// NewPrivateSymbol makes a private symbol described desc. It lives as long as the VM.
func (vm *VM) NewPrivateSymbol(desc string) (value.Value, error) {
	d, err := vm.AllocString(desc)
	if err != nil {
		return value.Undefined, err
	}
	sym, err := vm.newSymbol(d)
	if err != nil {
		return value.Undefined, err
	}
	vm.mem.Cell(mem.Ref(sym.Ref())).Aux |= value.SymPrivateAux
	if len(vm.privateSyms) == 0 {
		vm.privateSymLo, vm.privateSymHi = sym.Ref(), sym.Ref()
	}
	vm.privateSyms = append(vm.privateSyms, sym)
	vm.privateSymLo, vm.privateSymHi = min(vm.privateSymLo, sym.Ref()), max(vm.privateSymHi, sym.Ref())
	return sym, nil
}

func (vm *VM) isPrivateSymbol(k value.Value) bool {
	return k.IsSymbol() && vm.isPrivateSymRef(k.Ref())
}

// isPrivateSymRef reports whether a property key ref is a private symbol's: a symbol cell whose Aux
// has SymPrivateAux, as the kernels test it. The range check keeps it to two compares for a key made
// before the first private symbol or after the last.
func (vm *VM) isPrivateSymRef(ref uint32) bool {
	if ref < vm.privateSymLo || ref > vm.privateSymHi || ref == 0 {
		return false
	}
	c := vm.mem.Cell(mem.Ref(ref))
	return c.Tag == value.TagSymbol && c.Aux&value.SymPrivateAux != 0
}

// privateSymEntry is objRef's own element for the private symbol keyRef.
func (vm *VM) privateSymEntry(objRef, keyRef uint32) (cell uint32, off int, flags uint32, found bool) {
	if cell, off, found = vm.privateEntryLoc(objRef, keyRef); found {
		flags = vm.readU32(cell, off+value.PropFlagsOff)
	}
	return cell, off, flags, found
}

// privateSymRead is o.[[Get]](keyRef, receiver) for keyRef a private symbol: o's own element, its
// getter called with receiver; undefined when o has none or is a primitive.
func (vm *VM) privateSymRead(o value.Value, keyRef uint32, receiver value.Value) (value.Value, error) {
	if !o.IsObjectLike() {
		return value.Undefined, nil
	}
	cell, off, flags, found := vm.privateSymEntry(o.Ref(), keyRef)
	switch {
	case !found:
		return value.Undefined, nil
	case flags&value.PropAccessor != 0:
		getter := vm.accessorGetter(vm.entryPayload(cell, off))
		if !getter.IsFunction() {
			return value.Undefined, nil
		}
		return vm.callGetter(getter, receiver)
	}
	return vm.readBox(vm.entryRaw(cell, off).Ref()), nil
}

// privateSymSet is o.[[Set]](keyRef, v, receiver) for keyRef a private symbol: o's own element only
// is looked up, its setter called with receiver, and a value lands on receiver whatever its
// extensibility. It is false when receiver is a primitive, the element o or receiver has is
// read-only or an accessor with no setter, or receiver is a proxy without one (JS code cannot add
// one to a proxy; an embedder can).
func (vm *VM) privateSymSet(o value.Value, keyRef uint32, v, receiver value.Value) (bool, error) {
	if o.IsObjectLike() {
		if cell, off, flags, found := vm.privateSymEntry(o.Ref(), keyRef); found {
			if flags&value.PropAccessor != 0 {
				return vm.invokeSetterResult(vm.entryPayload(cell, off), receiver, v)
			}
			if flags&value.PropWritable == 0 {
				return false, nil
			}
		}
	}
	if !receiver.IsObjectLike() {
		return false, nil
	}
	cell, off, flags, found := vm.privateSymEntry(receiver.Ref(), keyRef)
	if found {
		if flags&(value.PropAccessor|value.PropWritable) != value.PropWritable {
			return false, nil
		}
		vm.writeBox(vm.entryRaw(cell, off).Ref(), v)
		return true, nil
	}
	if _, _, proxy := vm.proxyParts(receiver.Ref()); proxy {
		return false, nil
	}
	return true, vm.addPrivateSym(receiver.Ref(), keyRef, v, value.PropWritable|value.PropConfigurable)
}

// privateSymSetFailure is the TypeError strict code throws for privateSymSet's failed [[Set]].
func (vm *VM) privateSymSetFailure(o value.Value, keyRef uint32, receiver value.Value) error {
	if receiver.IsObjectLike() {
		if _, _, proxy := vm.proxyParts(receiver.Ref()); proxy {
			if _, _, _, found := vm.privateSymEntry(receiver.Ref(), keyRef); !found {
				return vm.typeErr(proxyPrivateMessage)
			}
		}
	}
	if o.IsObjectLike() {
		if _, _, _, found := vm.privateSymEntry(o.Ref(), keyRef); found {
			return vm.setFailure(receiver, o, keyRef)
		}
	}
	return vm.setFailure(receiver, receiver, keyRef)
}

// addPrivateSym gives objRef the element keyRef = v with the attributes flags.
func (vm *VM) addPrivateSym(objRef, keyRef uint32, v value.Value, flags uint32) error {
	box, err := vm.allocBox(v)
	if err != nil {
		return err
	}
	return vm.addPrivateEntry(objRef, keyRef, value.NewBox(box), flags)
}

// privateSymDefine is O.[[DefineOwnProperty]](keyRef, d) for keyRef a private symbol: an element of
// d's attributes, but never enumerable, validated against the one O has as any property is. A proxy
// takes none.
func (vm *VM) privateSymDefine(objRef, keyRef uint32, d descFields) (bool, error) {
	if _, _, proxy := vm.proxyParts(objRef); proxy {
		return false, nil
	}
	d.hasEnum = false
	cell, off, flags, found := vm.privateSymEntry(objRef, keyRef)
	if !found && !vm.isExtensible(objRef) {
		return false, nil
	}
	if found {
		if rerr := vm.validateRedefine(objRef, keyRef, d); rerr != nil {
			if _, isThrow := rerr.(*ThrownError); isThrow {
				return false, nil
			}
			return false, rerr
		}
	}
	flags = applyAttrBool(d.hasConfig, d.configurable, flags&value.PropConfigurable, value.PropConfigurable)
	var raw value.Value
	if d.hasGet || d.hasSet {
		getter, setter := value.Undefined, value.Undefined
		if found && vm.readU32(cell, off+value.PropFlagsOff)&value.PropAccessor != 0 {
			acc := vm.entryPayload(cell, off)
			getter, setter = vm.accessorGetter(acc), vm.accessorSetter(acc)
		}
		if d.hasGet {
			getter = d.getter
		}
		if d.hasSet {
			setter = d.setter
		}
		acc, err := vm.makeAccessor(getter, setter)
		if err != nil {
			return false, err
		}
		raw, flags = value.Value{Kind: 0, Payload: uint64(acc)}, flags|value.PropAccessor
	} else {
		var old uint32
		if found {
			old = vm.readU32(cell, off+value.PropFlagsOff)
		}
		switch {
		case found && old&value.PropAccessor == 0: // the element's box takes the value
			raw, flags = vm.entryRaw(cell, off), flags|old&value.PropWritable
			if d.hasValue {
				vm.writeBox(raw.Ref(), d.value)
			}
			flags = applyAttrBool(d.hasWritable, d.writable, flags, value.PropWritable)
		case found && !d.hasValue && !d.hasWritable: // a generic descriptor leaves an accessor one
			raw, flags = vm.entryRaw(cell, off), flags|value.PropAccessor
		default:
			val := value.Undefined
			if d.hasValue {
				val = d.value
			}
			flags = applyAttrBool(d.hasWritable, d.writable, flags, value.PropWritable)
			box, err := vm.allocBox(val)
			if err != nil {
				return false, err
			}
			raw = value.NewBox(box)
		}
	}
	if !found {
		return true, vm.addPrivateEntry(objRef, keyRef, raw, flags)
	}
	vm.writeCellValue(cell, off+value.PropValueOff, raw)
	vm.writeU32(cell, off+value.PropFlagsOff, flags|value.PropPrivate)
	vm.heap.ShapeReattr(objRef, cell, off)
	return true, nil
}

// privateSymDefineOrThrow is privateSymDefine as DefinePropertyOrThrow does it: an object literal's,
// a class's or an embedder's define of a private symbol's element.
func (vm *VM) privateSymDefineOrThrow(objRef, keyRef uint32, d descFields) error {
	ok, err := vm.privateSymDefine(objRef, keyRef, d)
	if err != nil || ok {
		return err
	}
	return vm.defineFailure(objRef, keyRef)
}

// privateSymPut is an embedder's o[k] = v (V8's Object::SetPrivate): o's element k takes v, added
// whatever o's extensibility, a proxy included, running no code (an accessor element is left as it
// is); a primitive o has none, so the write is dropped.
func (vm *VM) privateSymPut(o, k, v value.Value) error {
	if !o.IsObjectLike() {
		return nil
	}
	cell, off, flags, found := vm.privateSymEntry(o.Ref(), k.Ref())
	switch {
	case !found:
		return vm.addPrivateSym(o.Ref(), k.Ref(), v, value.PropWritable|value.PropConfigurable)
	case flags&value.PropAccessor == 0:
		vm.writeBox(vm.entryRaw(cell, off).Ref(), v)
	}
	return nil
}

// privateSymDelete is o.[[Delete]](keyRef) for keyRef a private symbol: o's own element goes, unless it is
// non-configurable, when this is false; a proxy's own element goes too, and its trap never runs.
func (vm *VM) privateSymDelete(o value.Value, keyRef uint32) bool {
	if !o.IsObjectLike() {
		return true
	}
	cell, off, flags, found := vm.privateSymEntry(o.Ref(), keyRef)
	if !found {
		return true
	}
	if flags&value.PropConfigurable == 0 {
		return false
	}
	if vm.watchedForGlobals(o.Ref()) {
		vm.bumpGlobalGen() // the removal moves the later entries, which a forwarded read may hold
	}
	vm.heap.RemoveEntry(o.Ref(), cell, off, flags)
	return true
}

// PrivateSymbolGet is o[k] for k a private symbol, which no code can see: o's own element, undefined
// and not found when o has none or is a primitive. ok is false when k is not a private symbol.
func (vm *VM) PrivateSymbolGet(o, k value.Value) (v value.Value, found, ok bool) {
	if !vm.isPrivateSymbol(k) {
		return value.Undefined, false, false
	}
	if o.IsObjectLike() {
		if box, has := vm.privateEntry(o.Ref(), k.Ref()); has {
			return vm.readBox(box), true, true
		}
	}
	return value.Undefined, false, true
}

// PrivateSymbolPut is an embedder's o[k] = v for k a private symbol (V8's Object::SetPrivate), as
// privateSymPut makes it. ok is false when k is not a private symbol.
func (vm *VM) PrivateSymbolPut(o, k, v value.Value) (ok bool, err error) {
	if !vm.isPrivateSymbol(k) {
		return false, nil
	}
	return true, vm.privateSymPut(o, k, v)
}

func (vm *VM) privateSymHas(o, k value.Value) bool {
	if !o.IsObjectLike() {
		return false
	}
	_, ok := vm.privateEntry(o.Ref(), k.Ref())
	return ok
}
