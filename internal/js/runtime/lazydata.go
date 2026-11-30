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
// property; redefining it makes it an ordinary one.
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
	return vm.defineOwnProp(target.Ref(), keyRef, v, flags)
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
	g := vm.accessorGetter(vm.entryPayload(eCell, eOff))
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
	return vm.defineOwnProp(objRef, keyRef, v, flags&(value.PropEnumerable|value.PropConfigurable)|value.PropWritable)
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
