package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// SetLazyDataProperty is V8's Object::SetLazyDataProperty: key on o becomes a data property whose
// value get computes the first time anything reads it, the property's own reflection included, after
// which it is an ordinary writable, configurable data property holding that value; a write before
// then replaces it with the value written. A get that fails leaves it lazy, for the next read.
//
// Until it is read it is an accessor pair bound over the realm's lazy targets (boundhost.go), its
// state (the holder, the key, enumerable, get's id in vm.lazyFuncs) in the bound arguments; the VM
// knows the getter by its target (lazyGetters), so [[GetOwnProperty]] reports the data property.
func (vm *VM) SetLazyDataProperty(o, key value.Value, get func() (value.Value, error), enumerable bool) error {
	return vm.defineDataAccessor(o, key, get, nil, false, enumerable)
}

// SetNativeDataProperty is V8's Object::SetNativeDataProperty: key on o is a data property, as its
// own reflection reports it (writable, configurable, enumerable when asked), whose value get computes
// on every read and whose writes set takes; without a set, a write makes it an ordinary data property
// holding the value. An object inheriting the property gets its own on a write, as for a data
// property; redefining it with a value or accessors makes it an ordinary one, while a define of its
// attributes alone, and freezing its holder, keep it native, as V8 keeps an AccessorInfo.
//
// Its [[Writable]] is its accessor's setter: a read-only one has none, so a write fails as for any
// read-only data property.
func (vm *VM) SetNativeDataProperty(o, key value.Value, get func() (value.Value, error), set func(value.Value) error, enumerable bool) error {
	return vm.defineDataAccessor(o, key, get, set, true, enumerable)
}

// defineDataAccessor makes key on o the accessor pair behind a lazy (native false) or native data
// property, bound (holder, key, enumerable, id, native).
func (vm *VM) defineDataAccessor(o, key value.Value, get func() (value.Value, error), set func(value.Value) error, native, enumerable bool) error {
	if !o.IsObjectLike() {
		return vm.throwType("a data property accessor on a primitive")
	}
	vm.lazyNext++
	id := vm.lazyNext
	if vm.lazyFuncs == nil {
		vm.lazyFuncs = map[uint32]func() (value.Value, error){}
	}
	vm.lazyFuncs[id] = get
	if set != nil {
		if vm.nativeSetters == nil {
			vm.nativeSetters = map[uint32]func(value.Value) error{}
		}
		vm.nativeSetters[id] = set
	}
	forget := func() {
		delete(vm.lazyFuncs, id)
		delete(vm.nativeSetters, id)
	}
	state := []value.Value{o, key, value.Bool(enumerable), value.Number(float64(id)), value.Bool(native)}
	getter, err := vm.newBoundHost(bhLazyDataGet, 0, state...)
	if err != nil {
		forget()
		return err
	}
	setter, err := vm.newBoundHost(bhLazyDataSet, 1, state...)
	if err != nil {
		forget()
		return err
	}
	return vm.DefineOwnProperty(o, key, PropertyDescriptor{Get: getter, Set: setter, Enumerable: enumerable, Configurable: true,
		HasGet: true, HasSet: true, HasEnumerable: true, HasConfigurable: true})
}

// lazyDataDefine replaces the lazy or native property key on target with a data property holding v.
// It writes the entry itself, below [[DefineOwnProperty]], which would read the property first.
func (vm *VM) lazyDataDefine(target, key, v value.Value, enumerable bool) error {
	if _, _, ok := vm.proxyParts(target.Ref()); ok {
		return vm.DefineOwnProperty(target, key, PropertyDescriptor{Value: v, Writable: true, Enumerable: enumerable,
			Configurable: true, HasValue: true, HasWritable: true, HasEnumerable: true, HasConfigurable: true})
	}
	keyRef, err := vm.propKeyOf(key)
	if err != nil {
		return err
	}
	flags := uint32(value.PropWritable | value.PropConfigurable)
	if enumerable {
		flags |= value.PropEnumerable
	}
	if eCell, eOff, cur, found := vm.ownEntry(target.Ref(), keyRef); found && cur&value.PropAccessor != 0 {
		flags = vm.dataAccessorFlags(vm.entryPayload(eCell, eOff), cur)
	}
	return vm.defineOwnProp(target.Ref(), keyRef, v, flags)
}

// dataAccessorFlags are the attributes of the lazy or native data property whose entry has flags and
// accessor cell acc, as a data property's.
func (vm *VM) dataAccessorFlags(acc, flags uint32) uint32 {
	flags &= value.PropEnumerable | value.PropConfigurable
	if vm.accessorSetter(acc).IsFunction() {
		flags |= value.PropWritable
	}
	return flags
}

// setDataAccessorAttrs gives the lazy or native data property keyRef of objRef, of accessor cell acc,
// the attributes flags (enumerable and configurable) and writable: a writable one is written through
// its bound setter, a read-only one has none.
func (vm *VM) setDataAccessorAttrs(objRef, keyRef, acc, flags uint32, writable bool) error {
	get, set := vm.accessorGetter(acc), value.Undefined
	if writable {
		if set = vm.accessorSetter(acc); !set.IsFunction() {
			args := vm.readU32(vm.objInternal(get.Ref()), value.BoundArgsOff)
			state := make([]value.Value, 5)
			for i := range state {
				state[i] = vm.elemAt(args, uint32(i))
			}
			var err error
			if set, err = vm.newBoundHost(bhLazyDataSet, 1, state...); err != nil {
				return err
			}
		}
	}
	return vm.defineAccessor(objRef, keyRef, get, set, flags&(value.PropEnumerable|value.PropConfigurable))
}

// dataAccessorWritable reports whether the own property keyRef of objRef is a lazy or native data
// property (ok), and its [[Writable]]: what V8 reads off an AccessorInfo's attributes, without
// computing its value as its descriptor would.
func (vm *VM) dataAccessorWritable(objRef, keyRef uint32) (writable, ok bool) {
	eCell, eOff, flags, found := vm.ownEntry(objRef, keyRef)
	if !found || flags&value.PropAccessor == 0 {
		return false, false
	}
	acc := vm.entryPayload(eCell, eOff)
	if !vm.isLazyDataGetter(vm.accessorGetter(acc)) {
		return false, false
	}
	return vm.dataAccessorFlags(acc, flags)&value.PropWritable != 0, true
}

// nativeDataAccessor reports whether the own entry of flags at (eCell, eOff) is a native data
// property's, returning its accessor cell.
func (vm *VM) nativeDataAccessor(eCell uint32, eOff int, flags uint32) (uint32, bool) {
	if flags&value.PropAccessor == 0 {
		return 0, false
	}
	acc := vm.entryPayload(eCell, eOff)
	g := vm.accessorGetter(acc)
	if !vm.isLazyDataGetter(g) {
		return 0, false
	}
	args := vm.readU32(vm.objInternal(g.Ref()), value.BoundArgsOff)
	return acc, vm.elemAt(args, 4) == value.True
}

// defineDataAccessorAttrs is [[DefineOwnProperty]] of keyRef on objRef with d when keyRef is a native
// data property and d sets none of its value or accessors: it stays native with the attributes d
// gives, or the define fails as ValidateAndApplyPropertyDescriptor fails it. handled is false for
// any other property or descriptor.
func (vm *VM) defineDataAccessorAttrs(objRef, keyRef uint32, d descFields) (handled, ok bool, err error) {
	if d.hasValue || d.hasGet || d.hasSet {
		return false, false, nil
	}
	eCell, eOff, flags, found := vm.ownEntry(objRef, keyRef)
	if !found {
		return false, false, nil
	}
	acc, native := vm.nativeDataAccessor(eCell, eOff, flags)
	if !native {
		return false, false, nil
	}
	flags = vm.dataAccessorFlags(acc, flags)
	writable := flags&value.PropWritable != 0
	if flags&value.PropConfigurable == 0 &&
		(d.hasConfig && d.configurable || d.hasEnum && d.enumerable != (flags&value.PropEnumerable != 0) || d.hasWritable && d.writable && !writable) {
		return true, false, nil
	}
	flags = setFlag(flags, value.PropEnumerable, d.hasEnum, d.enumerable)
	flags = setFlag(flags, value.PropConfigurable, d.hasConfig, d.configurable)
	if d.hasWritable {
		writable = d.writable
	}
	return true, true, vm.setDataAccessorAttrs(objRef, keyRef, acc, flags, writable)
}

// freezeDataAccessors makes the lazy and native data properties of objRef read-only, as freezing it
// makes its data properties.
func (vm *VM) freezeDataAccessors(objRef uint32) error {
	if len(vm.lazyGetters) == 0 {
		return nil
	}
	var keys []uint32
	vm.forEachEntry(objRef, func(cellRef uint32, eOff int, nameRef uint32) bool {
		f := vm.readU32(cellRef, eOff+value.PropFlagsOff)
		if f&value.PropAccessor != 0 && isOwnProperty(f) {
			acc := vm.entryPayload(cellRef, eOff)
			if vm.accessorSetter(acc).IsFunction() && vm.isLazyDataGetter(vm.accessorGetter(acc)) {
				keys = append(keys, nameRef)
			}
		}
		return true
	})
	for _, k := range keys {
		eCell, eOff, flags, found := vm.ownEntry(objRef, k)
		if !found {
			continue
		}
		if err := vm.setDataAccessorAttrs(objRef, k, vm.entryPayload(eCell, eOff), flags, false); err != nil {
			return err
		}
	}
	return nil
}

// hostLazyDataGet is a lazy or native data property's getter, bound (holder, key, enumerable, id,
// native): a lazy one becomes the data property it read.
func hostLazyDataGet(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	holder, key, enumerable, id := arg(args, 0), arg(args, 1), arg(args, 2) == value.True, uint32(vm.toNumber(arg(args, 3)))
	get := vm.lazyFuncs[id]
	if get == nil {
		return value.Undefined, nil
	}
	v, err := get()
	if err != nil || arg(args, 4) == value.True {
		return v, err
	}
	delete(vm.lazyFuncs, id)
	return v, vm.lazyDataDefine(holder, key, v, enumerable)
}

// hostLazyDataSet is its setter. A write to the holder (a write through another receiver never
// reaches it: [[Set]] treats the property as data, setWithReceiver) goes to a native property's set,
// and otherwise replaces the property with the value.
func hostLazyDataSet(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	holder, key, enumerable, id := arg(args, 0), arg(args, 1), arg(args, 2) == value.True, uint32(vm.toNumber(arg(args, 3)))
	if set := vm.nativeSetters[id]; set != nil && arg(args, 4) == value.True {
		return value.Undefined, set(arg(args, 5))
	}
	delete(vm.lazyFuncs, id)
	delete(vm.nativeSetters, id)
	return value.Undefined, vm.lazyDataDefine(holder, key, arg(args, 5), enumerable)
}

// realizeDataAccessor turns the lazy or native data property keyRef of objRef, if it is one, into the
// ordinary data property it reports, before a [[DefineOwnProperty]] reads it as its current state.
func (vm *VM) realizeDataAccessor(objRef, keyRef uint32) error {
	eCell, eOff, flags, found := vm.ownEntry(objRef, keyRef)
	if !found || flags&value.PropAccessor == 0 {
		return nil
	}
	acc := vm.entryPayload(eCell, eOff)
	g := vm.accessorGetter(acc)
	if !vm.isLazyDataGetter(g) {
		return nil
	}
	v, err := vm.Call(g, vm.refValue(objRef), nil)
	if err != nil {
		return err
	}
	if _, _, flags, found = vm.ownEntry(objRef, keyRef); !found || flags&value.PropAccessor == 0 {
		return nil // a lazy property became data as it was read
	}
	return vm.defineOwnProp(objRef, keyRef, v, vm.dataAccessorFlags(acc, flags))
}

// isLazyDataGetter reports whether g is the getter of a property SetLazyDataProperty made: a bound
// function over a realm's lazy getter target.
func (vm *VM) isLazyDataGetter(g value.Value) bool {
	if len(vm.lazyGetters) == 0 || !g.IsFunction() {
		return false
	}
	cell := vm.objInternal(g.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagBound {
		return false
	}
	target := vm.objInternal(vm.readU32(cell, value.BoundTargetOff))
	if target == 0 || vm.mem.Cell(mem.Ref(target)).Tag != value.TagFuncCell || vm.readU32(target, value.FuncKindOff) != value.FuncKindHost {
		return false
	}
	_, ok := vm.lazyGetters[vm.readU32(target, value.FuncTargetOff)]
	return ok
}
