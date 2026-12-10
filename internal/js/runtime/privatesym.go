package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Private symbols are V8's v8::Private: symbols whose properties are an object's own hidden
// elements. Reading, writing, deleting or testing a property by one ([[Get]], [[Set]], delete, `in`)
// touches only the object's own element, never its prototype chain, an accessor or a proxy's trap,
// and every reflection that lists keys (own keys, spread, Object.assign, JSON, structured clone) skips
// it, as it skips a class's private fields; an own-property query by the symbol (hasOwnProperty,
// getOwnPropertyDescriptor) does see it. An embedder keeps internal state on objects this way (node's
// transfer modes, module records).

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

func (vm *VM) privateSymGet(o, k value.Value) value.Value {
	if o.IsObjectLike() {
		if box, ok := vm.privateEntry(o.Ref(), k.Ref()); ok {
			return vm.readBox(box)
		}
	}
	return value.Undefined
}

// privateSymPut sets o's element k to v, adding it whatever o's extensibility; a primitive o has
// none, so the write is dropped.
func (vm *VM) privateSymPut(o, k, v value.Value) error {
	if !o.IsObjectLike() {
		return nil
	}
	if box, ok := vm.privateEntry(o.Ref(), k.Ref()); ok {
		vm.writeBox(box, v)
		return nil
	}
	return vm.addPrivate(o.Ref(), k.Ref(), v)
}

func (vm *VM) privateSymDelete(o, k value.Value) {
	if !o.IsObjectLike() {
		return
	}
	if cell, off, flags, ok := vm.ownEntryAny(o.Ref(), k.Ref()); ok && flags&value.PropPrivate != 0 {
		if vm.watchedForGlobals(o.Ref()) {
			vm.bumpGlobalGen() // the removal moves the later entries, which a forwarded read may hold
		}
		vm.heap.RemoveEntry(o.Ref(), cell, off, flags)
	}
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

// PrivateSymbolPut is o[k] = v for k a private symbol, as [[Set]] does it, running no code. ok is
// false when k is not a private symbol.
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
